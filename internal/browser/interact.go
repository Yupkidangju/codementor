package browser

import (
	"context"
	"fmt"
	"strings"
	"time"

	"codementor/internal/secret"
)

func (m *Manager) interactLocked(ctx context.Context, req InteractRequest) (InteractResult, error) {
	switch req.Action {
	case InteractScroll:
		return m.interactScrollLocked(ctx, req.Direction)
	case InteractViewport:
		return m.interactViewportLocked(ctx, req.Preset)
	case InteractClickSafe:
		return m.interactClickSafeLocked(ctx, req.TargetID)
	default:
		return InteractResult{}, fmt.Errorf("%w: 지원하지 않는 인터랙션 액션 %q", ErrBrowserWriteBlocked, req.Action)
	}
}

func (m *Manager) interactScrollLocked(ctx context.Context, rawDir string) (InteractResult, error) {
	dir := strings.ToLower(strings.TrimSpace(rawDir))
	var expr string
	switch dir {
	case "", "down":
		dir = "down"
		expr = `(() => { window.scrollBy(0, Math.max(240, Math.round(window.innerHeight * 0.8))); return Math.round(window.scrollY); })()`
	case "up":
		expr = `(() => { window.scrollBy(0, -Math.max(240, Math.round(window.innerHeight * 0.8))); return Math.round(window.scrollY); })()`
	case "top":
		expr = `(() => { window.scrollTo(0, 0); return 0; })()`
	case "bottom":
		expr = `(() => { window.scrollTo(0, (document.documentElement ? document.documentElement.scrollHeight : 0)); return Math.round(window.scrollY); })()`
	default:
		return InteractResult{}, fmt.Errorf("%w: 허용되지 않는 스크롤 방향 %q (up/down/top/bottom만 가능)", ErrBrowserTargetInvalid, dir)
	}

	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	rawY, err := m.evalReadOnlyJSON(callCtx, expr)
	if err != nil {
		return InteractResult{}, err
	}
	curURL := m.currentPageURL(callCtx)
	cErrs, _, nErrs, _, _ := m.telemetryCounts()
	return InteractResult{
		Action:      InteractScroll,
		URL:         secret.Sanitize(curURL),
		Viewport:    m.viewport,
		ConsoleErrs: cErrs,
		NetworkErrs: nErrs,
		Summary:     fmt.Sprintf("scrolled %s (scrollY=%s)", dir, strings.TrimSpace(string(rawY))),
	}, nil
}

func (m *Manager) interactViewportLocked(ctx context.Context, rawPreset ViewportPreset) (InteractResult, error) {
	w, h, norm := ViewportDimensions(string(rawPreset))
	if err := m.applyViewportLocked(ctx, norm); err != nil {
		return InteractResult{}, err
	}
	curURL := m.currentPageURL(ctx)
	cErrs, _, nErrs, _, _ := m.telemetryCounts()
	return InteractResult{
		Action:      InteractViewport,
		URL:         secret.Sanitize(curURL),
		Viewport:    norm,
		ConsoleErrs: cErrs,
		NetworkErrs: nErrs,
		Summary:     fmt.Sprintf("viewport changed to %s (%dx%d)", norm, w, h),
	}, nil
}

func (m *Manager) interactClickSafeLocked(ctx context.Context, targetID string) (InteractResult, error) {
	tid := strings.TrimSpace(targetID)
	tgt, ok := m.safeTargets[tid]
	if !ok {
		return InteractResult{}, fmt.Errorf("%w: %q는 유효한 스냅샷 대상이 아닙니다 (먼저 browser_snapshot 호출 필요)", ErrBrowserTargetInvalid, tid)
	}

	callCtx, cancel := context.WithTimeout(ctx, PageLoadTimeout)
	defer cancel()

	// Re-inspect live DOM attributes right before clicking (TOCTOU defense against page scripts mutating control into submit/input).
	beforeURL := m.currentPageURL(callCtx)
	liveInfo, found := m.inspectDOMTarget(callCtx, tgt.BackendNode, tgt.Role, tgt.Name, map[string]string{
		"expanded": tgt.AriaExpanded,
	})
	if !found {
		return InteractResult{}, fmt.Errorf("%w: 대상 요소 %q가 현재 DOM에 더 이상 존재하지 않습니다", ErrBrowserTargetInvalid, tid)
	}
	liveInfo.TargetID = tid
	if allowed, reason := IsSafeClickTarget(liveInfo, m.mode, m.approvedOrigin, OriginKey(beforeURL)); !allowed {
		return InteractResult{}, fmt.Errorf("%w: %s", ErrBrowserWriteBlocked, reason)
	}

	_ = m.cdp.Call(callCtx, m.pageSessID, "DOM.scrollIntoViewIfNeeded", map[string]any{
		"backendNodeId": tgt.BackendNode,
	}, nil)
	time.Sleep(50 * time.Millisecond)

	var box struct {
		Model struct {
			Content []float64 `json:"content"`
		} `json:"model"`
	}
	if err := m.cdp.Call(callCtx, m.pageSessID, "DOM.getBoxModel", map[string]any{
		"backendNodeId": tgt.BackendNode,
	}, &box); err != nil || len(box.Model.Content) < 8 {
		return InteractResult{}, fmt.Errorf("%w: 대상 요소 %q의 좌표를 계산할 수 없습니다", ErrBrowserTargetInvalid, tid)
	}
	cx := (box.Model.Content[0] + box.Model.Content[2] + box.Model.Content[4] + box.Model.Content[6]) / 4.0
	cy := (box.Model.Content[1] + box.Model.Content[3] + box.Model.Content[5] + box.Model.Content[7]) / 4.0

	// Dispatch left mouse click via CDP Input.dispatchMouseEvent.
	for _, ev := range []struct {
		evType string
		btn    string
		clicks int
	}{
		{"mouseMoved", "none", 0},
		{"mousePressed", "left", 1},
		{"mouseReleased", "left", 1},
	} {
		if err := m.cdp.Call(callCtx, m.pageSessID, "Input.dispatchMouseEvent", map[string]any{
			"type":       ev.evType,
			"x":          cx,
			"y":          cy,
			"button":     ev.btn,
			"clickCount": ev.clicks,
		}, nil); err != nil {
			return InteractResult{}, fmt.Errorf("click dispatch (%s): %w", ev.evType, err)
		}
	}

	time.Sleep(250 * time.Millisecond)

	afterURL := m.currentPageURL(callCtx)
	if afterURL != "" && !strings.EqualFold(afterURL, "about:blank") {
		if _, err := ValidateNavigationURL(callCtx, m.mode, m.approvedOrigin, afterURL, m.resolve); err != nil {
			_ = m.resetToBlankLocked(callCtx)
			m.safeTargets = map[string]SafeTargetInfo{}
			m.pageGen++
			return InteractResult{}, err
		}
	}
	if OriginKey(afterURL) != OriginKey(beforeURL) || afterURL != beforeURL {
		m.safeTargets = map[string]SafeTargetInfo{}
		m.pageGen++
	} else {
		// Refresh aria-expanded note if toggled on same page.
		afterInfo, okAfter := m.inspectDOMTarget(callCtx, tgt.BackendNode, tgt.Role, tgt.Name, nil)
		if okAfter {
			liveInfo.AriaExpanded = afterInfo.AriaExpanded
		}
	}

	cErrs, _, nErrs, _, _ := m.telemetryCounts()
	summary := fmt.Sprintf("clicked %s (<%s> %q)", tid, liveInfo.Tag, liveInfo.Name)
	if liveInfo.AriaExpanded != "" {
		summary += fmt.Sprintf(" [aria-expanded=%s]", liveInfo.AriaExpanded)
	}
	if afterURL != beforeURL {
		summary += " -> navigated to " + secret.Sanitize(afterURL)
	}
	return InteractResult{
		Action:      InteractClickSafe,
		URL:         secret.Sanitize(afterURL),
		Viewport:    m.viewport,
		ConsoleErrs: cErrs,
		NetworkErrs: nErrs,
		Summary:     summary,
	}, nil
}
