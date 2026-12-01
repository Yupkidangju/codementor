package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"codementor/internal/search"
	"codementor/internal/secret"
)

type axValue struct {
	Type  string `json:"type"`
	Value any    `json:"value"`
}

type axProperty struct {
	Name  string  `json:"name"`
	Value axValue `json:"value"`
}

type axNode struct {
	NodeID           string       `json:"nodeId"`
	Ignored          bool         `json:"ignored"`
	Role             axValue      `json:"role"`
	Name             axValue      `json:"name"`
	Value            axValue      `json:"value"`
	Properties       []axProperty `json:"properties"`
	ChildIDs         []string     `json:"childIds"`
	BackendDOMNodeID int64        `json:"backendDOMNodeId"`
}

type snapshotLayoutMeta struct {
	URL            string            `json:"url"`
	Title          string            `json:"title"`
	ViewportWidth  int               `json:"viewportWidth"`
	ViewportHeight int               `json:"viewportHeight"`
	ScrollWidth    int               `json:"scrollWidth"`
	ClientWidth    int               `json:"clientWidth"`
	ScrollHeight   int               `json:"scrollHeight"`
	OverflowX      bool              `json:"overflowX"`
	Styles         map[string]string `json:"styles"`
}

const snapshotLayoutJS = `(() => {
  const de = document.documentElement;
  const pick = (sel) => {
    const el = document.querySelector(sel);
    if (!el) return "";
    const cs = getComputedStyle(el);
    return cs.fontFamily + " | " + cs.fontSize + " | color=" + cs.color + " | bg=" + cs.backgroundColor + " | display=" + cs.display;
  };
  return {
    url: location.href,
    title: document.title || "",
    viewportWidth: window.innerWidth || 0,
    viewportHeight: window.innerHeight || 0,
    scrollWidth: de ? de.scrollWidth : 0,
    clientWidth: de ? de.clientWidth : 0,
    scrollHeight: de ? de.scrollHeight : 0,
    overflowX: de ? (de.scrollWidth > de.clientWidth + 1) : false,
    styles: {
      body: pick("body"),
      header: pick("header"),
      nav: pick("nav"),
      main: pick("main"),
      h1: pick("h1")
    }
  };
})()`

const elementSafetyCheckJS = `function() {
  const tag = (this.tagName || "").toLowerCase();
  const rect = this.getBoundingClientRect ? this.getBoundingClientRect() : {width: 0, height: 0, left: 0, top: 0};
  const cs = window.getComputedStyle ? getComputedStyle(this) : null;
  const visible = !!(
    rect && (rect.width > 0 || rect.height > 0) &&
    (!cs || (cs.display !== "none" && cs.visibility !== "hidden"))
  );
  return {
    tag: tag,
    role: this.getAttribute ? (this.getAttribute("role") || "") : "",
    inputType: this.getAttribute ? (this.getAttribute("type") || "") : "",
    href: this.getAttribute ? (this.getAttribute("href") || "") : "",
    targetAttr: this.getAttribute ? (this.getAttribute("target") || "") : "",
    hasDownload: !!(this.hasAttribute && this.hasAttribute("download")),
    insideForm: !!(this.closest && this.closest("form")),
    contentEditable: !!this.isContentEditable,
    ariaExpanded: this.getAttribute ? (this.getAttribute("aria-expanded") || "") : "",
    disabled: !!this.disabled || (this.getAttribute && this.getAttribute("aria-disabled") === "true"),
    visible: visible,
    text: (this.innerText || this.getAttribute && this.getAttribute("aria-label") || "").trim()
  };
}`

func (m *Manager) takeSnapshotLocked(ctx context.Context) (SnapshotResult, error) {
	callCtx, cancel := context.WithTimeout(ctx, PageLoadTimeout)
	defer cancel()

	layout := snapshotLayoutMeta{URL: m.currentPageURL(callCtx)}
	if rawLayout, err := m.evalReadOnlyJSON(callCtx, snapshotLayoutJS); err == nil {
		_ = json.Unmarshal(rawLayout, &layout)
	}

	var axResp struct {
		Nodes []axNode `json:"nodes"`
	}
	if err := m.cdp.Call(callCtx, m.pageSessID, "Accessibility.getFullAXTree", nil, &axResp); err != nil {
		return SnapshotResult{}, fmt.Errorf("Accessibility.getFullAXTree: %w", err)
	}

	pageOrigin := OriginKey(layout.URL)
	candidates, axLines := m.extractAXLinesAndSafeCandidates(callCtx, axResp.Nodes, pageOrigin)

	m.safeTargets = map[string]SafeTargetInfo{}
	for _, tgt := range candidates {
		m.safeTargets[tgt.TargetID] = tgt
	}

	cErrs, _, nErrs, _, _ := m.telemetryCounts()

	var b strings.Builder
	fmt.Fprintf(&b, "URL: %s\nTitle: %s\nViewport: %s (%dx%d) | Scroll: %dx%d | HorizontalOverflow: %v | ConsoleErrors: %d | NetworkErrors: %d\n",
		secret.Sanitize(layout.URL),
		secret.Sanitize(layout.Title),
		m.viewport,
		layout.ViewportWidth, layout.ViewportHeight,
		layout.ScrollWidth, layout.ScrollHeight,
		layout.OverflowX,
		cErrs, nErrs,
	)

	b.WriteString("\n[Computed Style Summary]\n")
	styleEmpty := true
	for _, k := range []string{"body", "header", "nav", "main", "h1"} {
		if v := strings.TrimSpace(layout.Styles[k]); v != "" {
			fmt.Fprintf(&b, "- %s: %s\n", k, v)
			styleEmpty = false
		}
	}
	if styleEmpty {
		b.WriteString("(no landmark styles)\n")
	}

	b.WriteString("\n[Accessibility Tree]\n")
	if len(axLines) == 0 {
		b.WriteString("(empty accessibility tree)\n")
	} else {
		for _, ln := range axLines {
			b.WriteString(ln)
			b.WriteByte('\n')
		}
	}

	b.WriteString("\n[Safe Interactive Targets (click_safe allow-list)]\n")
	if len(candidates) == 0 {
		b.WriteString("(none)\n")
	} else {
		for _, t := range candidates {
			extra := ""
			if t.AriaExpanded != "" {
				extra += " aria-expanded=" + t.AriaExpanded
			}
			if t.Role != "" {
				extra += " role=" + t.Role
			}
			fmt.Fprintf(&b, "- %s: <%s%s> %q\n", t.TargetID, t.Tag, extra, search.TruncateRunes(t.Name, 80))
		}
	}

	cleanText := secret.Sanitize(strings.TrimRight(b.String(), "\n"))
	trimmed, cut := search.TruncateUTF8Bytes(cleanText, MaxSnapshotBytes-64)
	if cut {
		trimmed += "\n[truncated at 24 KiB snapshot limit]"
	}

	return SnapshotResult{
		URL:         secret.Sanitize(layout.URL),
		Title:       secret.Sanitize(layout.Title),
		Viewport:    m.viewport,
		Text:        trimmed,
		Truncated:   cut,
		Targets:     candidates,
		OverflowX:   layout.OverflowX,
		ConsoleErrs: cErrs,
		NetworkErrs: nErrs,
	}, nil
}

func (m *Manager) evalReadOnlyJSON(ctx context.Context, expr string) (json.RawMessage, error) {
	var resp struct {
		Result struct {
			Type  string          `json:"type"`
			Value json.RawMessage `json:"value"`
		} `json:"result"`
	}
	err := m.cdp.Call(ctx, m.pageSessID, "Runtime.evaluate", map[string]any{
		"expression":    expr,
		"returnByValue": true,
	}, &resp)
	if err != nil {
		return nil, err
	}
	return resp.Result.Value, nil
}

func (m *Manager) extractAXLinesAndSafeCandidates(ctx context.Context, nodes []axNode, pageOrigin string) ([]SafeTargetInfo, []string) {
	if len(nodes) == 0 {
		return nil, nil
	}
	byID := make(map[string]axNode, len(nodes))
	for _, n := range nodes {
		byID[n.NodeID] = n
	}

	lines := make([]string, 0, 128)
	targets := make([]SafeTargetInfo, 0, 16)
	seenBackend := map[int64]bool{}
	nextTargetIdx := 1

	var walk func(nodeID string, depth int)
	walk = func(nodeID string, depth int) {
		if len(lines) >= 280 || depth > 14 {
			return
		}
		n, ok := byID[nodeID]
		if !ok {
			return
		}

		role := strings.TrimSpace(asString(n.Role.Value))
		name := strings.TrimSpace(asString(n.Name.Value))
		val := strings.TrimSpace(asString(n.Value.Value))
		props := axPropsMap(n.Properties)

		if !n.Ignored && role != "InlineTextBox" && role != "LineBreak" {
			shouldEmit := true
			if (role == "generic" || role == "none") && name == "" && val == "" && props["expanded"] == "" {
				shouldEmit = false
			}
			if shouldEmit && (name != "" || val != "" || isStructuralRole(role)) {
				indent := strings.Repeat("  ", min(depth, 8))
				var attrs []string
				for _, k := range []string{"expanded", "selected", "checked", "disabled", "level"} {
					if v, ok := props[k]; ok && v != "" {
						attrs = append(attrs, fmt.Sprintf("%s=%s", k, v))
					}
				}
				// Inspect interactive candidate via DOM/BackendNodeId for click_safe registry.
				if n.BackendDOMNodeID > 0 && !seenBackend[n.BackendDOMNodeID] && len(targets) < MaxSafeTargets && isCandidateAXNode(role, props) {
					seenBackend[n.BackendDOMNodeID] = true
					if info, ok := m.inspectDOMTarget(ctx, n.BackendDOMNodeID, role, name, props); ok {
						info.TargetID = fmt.Sprintf("b%d", nextTargetIdx)
						if allowed, _ := IsSafeClickTarget(info, m.mode, m.approvedOrigin, pageOrigin); allowed {
							nextTargetIdx++
							targets = append(targets, info)
							attrs = append(attrs, "target_id="+info.TargetID)
						}
					}
				}
				line := fmt.Sprintf("%s- %s", indent, role)
				if name != "" {
					line += fmt.Sprintf(" %q", search.TruncateRunes(name, 140))
				}
				if val != "" && val != name {
					line += fmt.Sprintf(" = %q", search.TruncateRunes(val, 80))
				}
				if len(attrs) > 0 {
					line += " [" + strings.Join(attrs, ", ") + "]"
				}
				lines = append(lines, line)
				depth++
			}
		}

		for _, cid := range n.ChildIDs {
			walk(cid, depth)
		}
	}

	walk(nodes[0].NodeID, 0)
	return targets, lines
}

func (m *Manager) inspectDOMTarget(ctx context.Context, backendNodeID int64, axRole, axName string, props map[string]string) (SafeTargetInfo, bool) {
	info := SafeTargetInfo{
		BackendNode:  backendNodeID,
		Role:         strings.ToLower(axRole),
		Name:         axName,
		AriaExpanded: props["expanded"],
		Disabled:     props["disabled"] == "true",
	}

	var resolved struct {
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
	}
	if err := m.cdp.Call(ctx, m.pageSessID, "DOM.resolveNode", map[string]any{
		"backendNodeId": backendNodeID,
	}, &resolved); err != nil || resolved.Object.ObjectID == "" {
		return info, false
	}

	var fnResp struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
	}
	err := m.cdp.Call(ctx, m.pageSessID, "Runtime.callFunctionOn", map[string]any{
		"objectId":            resolved.Object.ObjectID,
		"functionDeclaration": elementSafetyCheckJS,
		"returnByValue":       true,
	}, &fnResp)
	_ = m.cdp.Call(ctx, m.pageSessID, "Runtime.releaseObject", map[string]any{"objectId": resolved.Object.ObjectID}, nil)
	if err != nil || len(fnResp.Result.Value) == 0 {
		return info, false
	}

	var domMeta struct {
		Tag             string `json:"tag"`
		Role            string `json:"role"`
		InputType       string `json:"inputType"`
		Href            string `json:"href"`
		TargetAttr      string `json:"targetAttr"`
		HasDownload     bool   `json:"hasDownload"`
		InsideForm      bool   `json:"insideForm"`
		ContentEditable bool   `json:"contentEditable"`
		AriaExpanded    string `json:"ariaExpanded"`
		Disabled        bool   `json:"disabled"`
		Visible         bool   `json:"visible"`
		Text            string `json:"text"`
	}
	if json.Unmarshal(fnResp.Result.Value, &domMeta) != nil {
		return info, false
	}
	info.Tag = strings.ToLower(strings.TrimSpace(domMeta.Tag))
	if domMeta.Role != "" {
		info.Role = strings.ToLower(strings.TrimSpace(domMeta.Role))
	}
	info.InputType = strings.ToLower(strings.TrimSpace(domMeta.InputType))
	info.Href = strings.TrimSpace(domMeta.Href)
	info.TargetAttr = strings.ToLower(strings.TrimSpace(domMeta.TargetAttr))
	info.HasDownload = domMeta.HasDownload
	info.InsideForm = domMeta.InsideForm
	info.ContentEdit = domMeta.ContentEditable
	if domMeta.AriaExpanded != "" {
		info.AriaExpanded = domMeta.AriaExpanded
	}
	info.Disabled = info.Disabled || domMeta.Disabled
	info.Visible = domMeta.Visible
	if info.Name == "" {
		info.Name = domMeta.Text
	}
	return info, true
}

func axPropsMap(props []axProperty) map[string]string {
	out := map[string]string{}
	for _, p := range props {
		out[strings.ToLower(p.Name)] = asString(p.Value.Value)
	}
	return out
}

func asString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprintf("%v", t)
	}
}

func isCandidateAXNode(role string, props map[string]string) bool {
	if props["expanded"] != "" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "tab", "switch", "button", "link", "disclosuretriangle":
		return true
	default:
		return false
	}
}

func isStructuralRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "rootwebarea", "banner", "navigation", "main", "complementary", "contentinfo", "region", "heading", "tablist", "tab", "tabpanel", "table", "row", "columnheader", "list", "button", "link", "switch", "disclosuretriangle":
		return true
	default:
		return false
	}
}
