package browser

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"codementor/internal/search"
	"codementor/internal/secret"
)

type consoleLogEntry struct {
	Level     string
	Text      string
	Timestamp time.Time
}

type networkEventEntry struct {
	Kind       string // "http_error" | "network_failed" | "blocked"
	Method     string
	StatusCode int
	URL        string
	Detail     string
	Timestamp  time.Time
}

type docResponseEntry struct {
	FrameID   string
	LoaderID  string
	RequestID string
	URL       string
	Status    int
}

func (m *Manager) resetTelemetry() {
	m.teleMu.Lock()
	m.consoleLogs = nil
	m.networkEvents = nil
	m.pendingReqURL = map[string]pendingReqInfo{}
	m.mainDocResponses = nil
	m.unclassifiedDocs = nil
	m.navFrameID = m.mainFrameID
	m.navLoaderID = ""
	m.confirmedMainFrameID = ""
	m.confirmedMainLoader = ""
	m.confirmedMainStatus = 0
	m.lastDocStatus = 0
	m.lastDocBaseHash = [32]byte{}
	m.hasLastDocBaseHash = false
	m.consoleErrCount = 0
	m.consoleWarnCount = 0
	m.networkErrCount = 0
	m.blockedCount = 0
	m.teleMu.Unlock()
}

func (m *Manager) snapshotCommittedMainDoc() (frameID, loaderID string, status int, baseHash [32]byte, hasBase bool) {
	m.teleMu.Lock()
	defer m.teleMu.Unlock()
	fid := m.confirmedMainFrameID
	if fid == "" {
		fid = m.navFrameID
	}
	if fid == "" {
		fid = m.mainFrameID
	}
	lid := m.confirmedMainLoader
	if lid == "" {
		lid = m.navLoaderID
	}
	st := m.confirmedMainStatus
	if st == 0 {
		st = m.lastDocStatus
	}
	return fid, lid, st, m.lastDocBaseHash, m.hasLastDocBaseHash
}

func (m *Manager) restoreCommittedMainDoc(frameID, loaderID string, status int, baseHash [32]byte) {
	m.teleMu.Lock()
	defer m.teleMu.Unlock()
	if fid := strings.TrimSpace(frameID); fid != "" {
		if m.mainFrameID == "" {
			m.mainFrameID = fid
		}
		m.navFrameID = fid
		m.confirmedMainFrameID = fid
	} else if m.mainFrameID != "" {
		m.navFrameID = m.mainFrameID
		m.confirmedMainFrameID = m.mainFrameID
	}
	if lid := strings.TrimSpace(loaderID); lid != "" {
		m.navLoaderID = lid
		m.confirmedMainLoader = lid
	}
	if status > 0 {
		m.confirmedMainStatus = status
		m.lastDocStatus = status
	}
	m.lastDocBaseHash = baseHash
	m.hasLastDocBaseHash = true
}

func (m *Manager) recordMainDocBaseHash(h [32]byte) {
	m.teleMu.Lock()
	m.lastDocBaseHash = h
	m.hasLastDocBaseHash = true
	m.teleMu.Unlock()
}

func (m *Manager) setMainFrameID(frameID string) {
	m.teleMu.Lock()
	m.mainFrameID = strings.TrimSpace(frameID)
	if m.mainFrameID != "" {
		m.promoteUnclassifiedDocsLocked()
		if m.navFrameID == "" {
			m.navFrameID = m.mainFrameID
		}
	}
	m.teleMu.Unlock()
}

func (m *Manager) getMainFrameID() string {
	m.teleMu.Lock()
	defer m.teleMu.Unlock()
	return m.mainFrameID
}

func (m *Manager) setNavigationTarget(frameID, loaderID string) {
	m.teleMu.Lock()
	defer m.teleMu.Unlock()
	if fid := strings.TrimSpace(frameID); fid != "" {
		// Page.navigate always targets the top-level frame.
		m.mainFrameID = fid
		m.promoteUnclassifiedDocsLocked()
		m.navFrameID = fid
	}
	if lid := strings.TrimSpace(loaderID); lid != "" {
		m.navLoaderID = lid
	}
	m.recomputeMainDocStatusLocked()
}

func (m *Manager) appendMainDocResponseLocked(e docResponseEntry) {
	if len(m.mainDocResponses) >= 64 {
		copy(m.mainDocResponses, m.mainDocResponses[1:])
		m.mainDocResponses[len(m.mainDocResponses)-1] = e
		return
	}
	m.mainDocResponses = append(m.mainDocResponses, e)
}

func (m *Manager) appendUnclassifiedDocLocked(e docResponseEntry) {
	if len(m.unclassifiedDocs) >= 64 {
		// Preserve index 0 (likely the earliest top-level document before mainFrameID is known)
		// and roll indices 1..63.
		copy(m.unclassifiedDocs[1:], m.unclassifiedDocs[2:])
		m.unclassifiedDocs[len(m.unclassifiedDocs)-1] = e
		return
	}
	m.unclassifiedDocs = append(m.unclassifiedDocs, e)
}

func (m *Manager) promoteUnclassifiedDocsLocked() {
	if m.mainFrameID == "" || len(m.unclassifiedDocs) == 0 {
		return
	}
	for _, d := range m.unclassifiedDocs {
		if d.FrameID == m.mainFrameID || (d.FrameID == "" && m.navLoaderID != "" && d.LoaderID == m.navLoaderID) {
			m.appendMainDocResponseLocked(d)
		}
	}
	m.unclassifiedDocs = nil
}

func (m *Manager) recordDocResponseLocked(e docResponseEntry) {
	if m.mainFrameID != "" {
		isMain := e.FrameID == m.mainFrameID || (e.FrameID == "" && m.navLoaderID != "" && e.LoaderID == m.navLoaderID)
		if !isMain {
			return
		}
		m.appendMainDocResponseLocked(e)
		m.recomputeMainDocStatusLocked()
		return
	}
	m.appendUnclassifiedDocLocked(e)
	if m.navLoaderID != "" && e.LoaderID == m.navLoaderID {
		m.confirmedMainFrameID = e.FrameID
		m.confirmedMainLoader = e.LoaderID
		m.confirmedMainStatus = e.Status
		m.lastDocStatus = e.Status
		return
	}
	if m.navFrameID == "" && m.navLoaderID == "" && m.confirmedMainStatus == 0 {
		m.lastDocStatus = e.Status
	}
}

func (m *Manager) hasMainDocResponseForLocked(frameID, loaderID string) bool {
	if m.confirmedMainStatus > 0 && loaderID != "" && m.confirmedMainLoader == loaderID &&
		(frameID == "" || m.confirmedMainFrameID == "" || m.confirmedMainFrameID == frameID) {
		return true
	}
	for i := len(m.mainDocResponses) - 1; i >= 0; i-- {
		d := m.mainDocResponses[i]
		if loaderID != "" && d.LoaderID == loaderID && (frameID == "" || d.FrameID == "" || d.FrameID == frameID) {
			return true
		}
	}
	return false
}

func (m *Manager) recomputeMainDocStatusLocked() {
	if m.navLoaderID != "" {
		for i := len(m.mainDocResponses) - 1; i >= 0; i-- {
			d := m.mainDocResponses[i]
			if d.LoaderID == m.navLoaderID && (m.navFrameID == "" || d.FrameID == "" || d.FrameID == m.navFrameID) {
				m.confirmedMainFrameID = m.navFrameID
				if m.confirmedMainFrameID == "" {
					m.confirmedMainFrameID = d.FrameID
				}
				m.confirmedMainLoader = m.navLoaderID
				m.confirmedMainStatus = d.Status
				m.lastDocStatus = d.Status
				return
			}
		}
		if m.confirmedMainStatus > 0 && m.confirmedMainLoader == m.navLoaderID &&
			(m.navFrameID == "" || m.confirmedMainFrameID == "" || m.confirmedMainFrameID == m.navFrameID) {
			m.lastDocStatus = m.confirmedMainStatus
			return
		}
		m.confirmedMainFrameID = ""
		m.confirmedMainLoader = ""
		m.confirmedMainStatus = 0
		m.lastDocStatus = 0
		return
	}
	if m.navFrameID != "" {
		for i := len(m.mainDocResponses) - 1; i >= 0; i-- {
			d := m.mainDocResponses[i]
			if d.FrameID == m.navFrameID {
				m.confirmedMainFrameID = m.navFrameID
				m.confirmedMainLoader = d.LoaderID
				m.confirmedMainStatus = d.Status
				m.lastDocStatus = d.Status
				return
			}
		}
		if m.confirmedMainStatus > 0 && m.confirmedMainFrameID == m.navFrameID {
			m.lastDocStatus = m.confirmedMainStatus
			return
		}
		m.confirmedMainFrameID = ""
		m.confirmedMainLoader = ""
		m.confirmedMainStatus = 0
		m.lastDocStatus = 0
		return
	}
	if len(m.mainDocResponses) > 0 {
		d := m.mainDocResponses[len(m.mainDocResponses)-1]
		m.confirmedMainFrameID = d.FrameID
		m.confirmedMainLoader = d.LoaderID
		m.confirmedMainStatus = d.Status
		m.lastDocStatus = d.Status
		return
	}
	if len(m.unclassifiedDocs) > 0 && m.confirmedMainStatus == 0 {
		m.lastDocStatus = m.unclassifiedDocs[len(m.unclassifiedDocs)-1].Status
		return
	}
	m.confirmedMainFrameID = ""
	m.confirmedMainLoader = ""
	m.confirmedMainStatus = 0
	m.lastDocStatus = 0
}

type pendingReqInfo struct {
	URL      string
	Method   string
	Type     string
	FrameID  string
	LoaderID string
}

func (m *Manager) telemetryCounts() (consoleErrs, consoleWarns, networkErrs, blocked, lastStatus int) {
	m.teleMu.Lock()
	defer m.teleMu.Unlock()
	return m.consoleErrCount, m.consoleWarnCount, m.networkErrCount, m.blockedCount, m.lastDocStatus
}

func (m *Manager) recordBlockedEvent(code, method, rawURL string) {
	m.teleMu.Lock()
	defer m.teleMu.Unlock()
	m.blockedCount++
	m.appendNetworkLocked(networkEventEntry{
		Kind:      "blocked",
		Method:    strings.ToUpper(strings.TrimSpace(method)),
		URL:       secret.Sanitize(rawURL),
		Detail:    code,
		Timestamp: time.Now(),
	})
}

func (m *Manager) appendConsoleLocked(e consoleLogEntry) {
	if len(m.consoleLogs) >= MaxConsoleEntries {
		copy(m.consoleLogs, m.consoleLogs[1:])
		m.consoleLogs[len(m.consoleLogs)-1] = e
		return
	}
	m.consoleLogs = append(m.consoleLogs, e)
}

func (m *Manager) appendNetworkLocked(e networkEventEntry) {
	if len(m.networkEvents) >= MaxNetworkFailures {
		copy(m.networkEvents, m.networkEvents[1:])
		m.networkEvents[len(m.networkEvents)-1] = e
		return
	}
	m.networkEvents = append(m.networkEvents, e)
}

func (m *Manager) handleOrderedCDPEvent(method, _ string, params json.RawMessage) {
	switch method {
	case "Runtime.consoleAPICalled":
		var p struct {
			Type string `json:"type"`
			Args []struct {
				Type        string `json:"type"`
				Value       any    `json:"value"`
				Description string `json:"description"`
			} `json:"args"`
			StackTrace *struct {
				CallFrames []struct {
					FunctionName string `json:"functionName"`
					URL          string `json:"url"`
					LineNumber   int    `json:"lineNumber"`
				} `json:"callFrames"`
			} `json:"stackTrace"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		lvl := strings.ToLower(strings.TrimSpace(p.Type))
		if lvl != "error" && lvl != "warning" && lvl != "assert" {
			return
		}
		var parts []string
		for _, a := range p.Args {
			switch {
			case a.Description != "":
				parts = append(parts, a.Description)
			case a.Value != nil:
				parts = append(parts, fmt.Sprintf("%v", a.Value))
			}
		}
		msg := strings.TrimSpace(strings.Join(parts, " "))
		if p.StackTrace != nil && len(p.StackTrace.CallFrames) > 0 {
			f := p.StackTrace.CallFrames[0]
			if f.URL != "" {
				msg = fmt.Sprintf("%s (%s:%d)", msg, f.URL, f.LineNumber+1)
			}
		}
		msg = secret.Sanitize(search.TruncateRunes(msg, 400))
		m.teleMu.Lock()
		if lvl == "warning" {
			m.consoleWarnCount++
		} else {
			lvl = "error"
			m.consoleErrCount++
		}
		m.appendConsoleLocked(consoleLogEntry{Level: lvl, Text: msg, Timestamp: time.Now()})
		m.teleMu.Unlock()

	case "Runtime.exceptionThrown":
		var p struct {
			ExceptionDetails struct {
				Text       string `json:"text"`
				URL        string `json:"url"`
				LineNumber int    `json:"lineNumber"`
				Exception  *struct {
					Description string `json:"description"`
				} `json:"exception"`
			} `json:"exceptionDetails"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		text := p.ExceptionDetails.Text
		if p.ExceptionDetails.Exception != nil && p.ExceptionDetails.Exception.Description != "" {
			text = p.ExceptionDetails.Exception.Description
		}
		if p.ExceptionDetails.URL != "" {
			text = fmt.Sprintf("%s (%s:%d)", text, p.ExceptionDetails.URL, p.ExceptionDetails.LineNumber+1)
		}
		m.teleMu.Lock()
		m.consoleErrCount++
		m.appendConsoleLocked(consoleLogEntry{
			Level:     "exception",
			Text:      secret.Sanitize(search.TruncateRunes(strings.TrimSpace(text), 400)),
			Timestamp: time.Now(),
		})
		m.teleMu.Unlock()

	case "Page.frameNavigated":
		var p struct {
			Frame struct {
				ID       string `json:"id"`
				ParentID string `json:"parentId"`
				LoaderID string `json:"loaderId"`
				URL      string `json:"url"`
			} `json:"frame"`
		}
		if json.Unmarshal(params, &p) != nil || p.Frame.ID == "" || p.Frame.ParentID != "" {
			return
		}
		if strings.EqualFold(strings.TrimSpace(p.Frame.URL), "about:blank") {
			return
		}
		m.teleMu.Lock()
		if m.mainFrameID == "" {
			m.mainFrameID = p.Frame.ID
			m.promoteUnclassifiedDocsLocked()
		}
		if m.navFrameID == "" {
			m.navFrameID = p.Frame.ID
		}
		if p.Frame.ID == m.navFrameID && p.Frame.LoaderID != "" {
			if m.navLoaderID == "" || m.hasMainDocResponseForLocked(p.Frame.ID, p.Frame.LoaderID) {
				m.navLoaderID = p.Frame.LoaderID
				m.recomputeMainDocStatusLocked()
			}
		}
		m.teleMu.Unlock()

	case "Network.requestWillBeSent":
		var p struct {
			RequestID string `json:"requestId"`
			FrameID   string `json:"frameId"`
			LoaderID  string `json:"loaderId"`
			Type      string `json:"type"`
			Request   struct {
				URL    string `json:"url"`
				Method string `json:"method"`
			} `json:"request"`
		}
		if json.Unmarshal(params, &p) != nil || p.RequestID == "" {
			return
		}
		m.teleMu.Lock()
		if m.pendingReqURL == nil {
			m.pendingReqURL = map[string]pendingReqInfo{}
		}
		if len(m.pendingReqURL) > 512 {
			m.pendingReqURL = map[string]pendingReqInfo{}
		}
		m.pendingReqURL[p.RequestID] = pendingReqInfo{
			URL:      p.Request.URL,
			Method:   p.Request.Method,
			Type:     p.Type,
			FrameID:  p.FrameID,
			LoaderID: p.LoaderID,
		}
		m.teleMu.Unlock()

	case "Network.responseReceived":
		var p struct {
			RequestID string `json:"requestId"`
			FrameID   string `json:"frameId"`
			LoaderID  string `json:"loaderId"`
			Type      string `json:"type"`
			Response  struct {
				URL        string `json:"url"`
				Status     int    `json:"status"`
				StatusText string `json:"statusText"`
			} `json:"response"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		m.teleMu.Lock()
		reqInfo := m.pendingReqURL[p.RequestID]
		delete(m.pendingReqURL, p.RequestID)
		resType := p.Type
		if resType == "" {
			resType = reqInfo.Type
		}
		frameID := p.FrameID
		if frameID == "" {
			frameID = reqInfo.FrameID
		}
		loaderID := p.LoaderID
		if loaderID == "" {
			loaderID = reqInfo.LoaderID
		}
		if strings.EqualFold(resType, "Document") && p.Response.Status > 0 {
			m.recordDocResponseLocked(docResponseEntry{
				FrameID:   frameID,
				LoaderID:  loaderID,
				RequestID: p.RequestID,
				URL:       secret.Sanitize(p.Response.URL),
				Status:    p.Response.Status,
			})
		}
		if p.Response.Status >= 400 {
			m.networkErrCount++
			method := reqInfo.Method
			if method == "" {
				method = "GET"
			}
			m.appendNetworkLocked(networkEventEntry{
				Kind:       "http_error",
				Method:     method,
				StatusCode: p.Response.Status,
				URL:        secret.Sanitize(p.Response.URL),
				Detail:     secret.Sanitize(p.Response.StatusText),
				Timestamp:  time.Now(),
			})
		}
		m.teleMu.Unlock()

	case "Network.loadingFailed":
		var p struct {
			RequestID     string `json:"requestId"`
			Type          string `json:"type"`
			ErrorText     string `json:"errorText"`
			BlockedReason string `json:"blockedReason"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		m.teleMu.Lock()
		reqInfo := m.pendingReqURL[p.RequestID]
		delete(m.pendingReqURL, p.RequestID)
		// Only record genuine failures; BlockedByClient from our own guard is already tracked unless not recorded yet.
		if reqInfo.URL != "" && p.ErrorText != "net::ERR_ABORTED" {
			m.networkErrCount++
			detail := strings.TrimSpace(p.ErrorText)
			if p.BlockedReason != "" {
				detail += " (" + p.BlockedReason + ")"
			}
			m.appendNetworkLocked(networkEventEntry{
				Kind:      "network_failed",
				Method:    reqInfo.Method,
				URL:       secret.Sanitize(reqInfo.URL),
				Detail:    secret.Sanitize(detail),
				Timestamp: time.Now(),
			})
		}
		m.teleMu.Unlock()
	}
}

func (m *Manager) buildConsoleNetworkResult(curURL string) ConsoleNetworkResult {
	m.teleMu.Lock()
	cLogs := append([]consoleLogEntry(nil), m.consoleLogs...)
	nEvents := append([]networkEventEntry(nil), m.networkEvents...)
	cErrs := m.consoleErrCount
	cWarns := m.consoleWarnCount
	nErrs := m.networkErrCount
	blocked := m.blockedCount
	m.teleMu.Unlock()

	var b strings.Builder
	fmt.Fprintf(&b, "URL: %s\n", secret.Sanitize(curURL))
	fmt.Fprintf(&b, "Counts: console_errors=%d, console_warnings=%d, network_failures=%d, guard_blocked=%d\n\n",
		cErrs, cWarns, nErrs, blocked)

	b.WriteString("[Console Errors & Warnings]\n")
	if len(cLogs) == 0 {
		b.WriteString("(none)\n")
	} else {
		for _, item := range cLogs {
			fmt.Fprintf(&b, "- [%s] %s\n", item.Level, item.Text)
		}
	}

	b.WriteString("\n[Failed / 4xx-5xx / Guard-Blocked Network Requests]\n")
	if len(nEvents) == 0 {
		b.WriteString("(none)\n")
	} else {
		for _, item := range nEvents {
			if item.StatusCode > 0 {
				fmt.Fprintf(&b, "- [%s %d] %s %s (%s)\n", item.Kind, item.StatusCode, item.Method, item.URL, item.Detail)
			} else {
				fmt.Fprintf(&b, "- [%s] %s %s (%s)\n", item.Kind, item.Method, item.URL, item.Detail)
			}
		}
	}

	raw := secret.Sanitize(strings.TrimRight(b.String(), "\n"))
	trimmed, cut := search.TruncateUTF8Bytes(raw, MaxConsoleNetworkBytes-64)
	if cut {
		trimmed += "\n[truncated at 16 KiB console/network limit]"
	}
	return ConsoleNetworkResult{
		URL:          secret.Sanitize(curURL),
		ConsoleErrs:  cErrs,
		ConsoleWarns: cWarns,
		NetworkErrs:  nErrs,
		BlockedCount: blocked,
		Text:         trimmed,
		Truncated:    cut,
	}
}
