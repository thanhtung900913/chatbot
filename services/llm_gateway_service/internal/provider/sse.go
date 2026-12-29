package provider

import (
	"bufio"
	"io"
	"strings"
)

// SSEMessage represents a single Server-Sent Event frame read from an upstream provider.
type SSEMessage struct {
	Event string
	Data  string
}

// ReadSSE reads Server-Sent Events from r and invokes fn for each complete frame.
// It handles multi-line data fields, comments, and ignores blank keep-alive frames.
func ReadSSE(r io.Reader, fn func(SSEMessage) error) error {
	scanner := bufio.NewScanner(r)
	// Support large JSON chunks (e.g., tool arguments).
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	var (
		eventType string
		dataLines []string
	)

	dispatch := func() error {
		if len(dataLines) == 0 {
			eventType = ""
			return nil
		}
		msg := SSEMessage{
			Event: eventType,
			Data:  strings.Join(dataLines, "\n"),
		}
		eventType = ""
		dataLines = dataLines[:0]
		return fn(msg)
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if err := dispatch(); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if after, ok := strings.CutPrefix(line, "event:"); ok {
			eventType = strings.TrimSpace(after)
			continue
		}
		if after, ok := strings.CutPrefix(line, "data:"); ok {
			dataLines = append(dataLines, strings.TrimPrefix(after, " "))
			continue
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return dispatch()
}
