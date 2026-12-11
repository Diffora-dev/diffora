package draft

import (
	"fmt"
	"io"
	"strings"
	"time"
)

// Log writes a debugging record of a run. All methods are safe on a nil *Log.
// Secrets passed to NewLog are replaced with [redacted] wherever they appear.
type Log struct {
	w       io.Writer
	secrets []string
	start   time.Time
}

// NewLog returns a Log that writes to w.
func NewLog(w io.Writer, secrets ...string) *Log {
	var keep []string
	for _, s := range secrets {
		if s != "" {
			keep = append(keep, s)
		}
	}
	return &Log{w: w, secrets: keep, start: time.Now()}
}

func (l *Log) write(s string) {
	if l == nil || l.w == nil {
		return
	}
	for _, sec := range l.secrets {
		s = strings.ReplaceAll(s, sec, "[redacted]")
	}
	io.WriteString(l.w, s)
}

// Printf writes one line, prefixed with the time since the run started.
func (l *Log) Printf(format string, args ...any) {
	if l == nil {
		return
	}
	l.write(fmt.Sprintf("[%6.1fs] %s\n", time.Since(l.start).Seconds(), fmt.Sprintf(format, args...)))
}

// Block writes a titled block of text, such as a prompt or a reply.
func (l *Log) Block(title, body string) {
	if l == nil {
		return
	}
	l.write(fmt.Sprintf("----- %s -----\n%s\n----- end %s -----\n", title, strings.TrimRight(body, "\n"), title))
}
