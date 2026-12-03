package ui

import (
	"bytes"
	"strings"
	"sync"
)

// LogBuffer captures recent log lines in a bounded ring buffer for the dashboard UI.
type LogBuffer struct {
	mu    sync.Mutex
	lines []string
	max   int
	part  bytes.Buffer
}

func NewLogBuffer(maxLines int) *LogBuffer {
	if maxLines <= 0 {
		maxLines = 200
	}
	return &LogBuffer{max: maxLines}
}

func (b *LogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, ch := range p {
		if ch == '\n' {
			line := strings.TrimRight(b.part.String(), "\r")
			b.part.Reset()
			if line != "" {
				b.lines = append(b.lines, line)
				if len(b.lines) > b.max {
					b.lines = append([]string(nil), b.lines[len(b.lines)-b.max:]...)
				}
			}
			continue
		}
		b.part.WriteByte(ch)
	}
	return len(p), nil
}

func (b *LogBuffer) Lines() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, len(b.lines))
	copy(out, b.lines)
	if b.part.Len() > 0 {
		out = append(out, b.part.String())
	}
	return out
}
