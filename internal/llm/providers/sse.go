package providers

import (
	"bufio"
	"io"
	"strings"
)

// readSSEEvents parses standard WHATWG Server-Sent Events frames, concatenating multi-line
// `data:` fields with `\n` until an empty event-boundary line or EOF before invoking handle.
func readSSEEvents(r io.Reader, handle func(eventType, data string) error) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 16*1024), 4*1024*1024)

	eventType := ""
	var dataLines []string

	flush := func() error {
		if len(dataLines) == 0 {
			eventType = ""
			return nil
		}
		payload := strings.Join(dataLines, "\n")
		curEvent := eventType
		eventType = ""
		dataLines = dataLines[:0]
		return handle(curEvent, payload)
	}

	firstLine := true
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		if firstLine {
			line = strings.TrimPrefix(line, "\uFEFF")
			firstLine = false
		}
		if line == "" {
			if err := flush(); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field := line
		value := ""
		if colon := strings.IndexByte(line, ':'); colon >= 0 {
			field = line[:colon]
			value = line[colon+1:]
			if strings.HasPrefix(value, " ") {
				value = value[1:]
			}
		}
		switch field {
		case "event":
			eventType = value
		case "data":
			dataLines = append(dataLines, value)
		}
	}

	if err := scanner.Err(); err != nil {
		return err
	}
	return flush()
}
