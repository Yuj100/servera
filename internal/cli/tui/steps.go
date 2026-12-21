package tui

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Step is one line of a process: done (✓ and how long), now (a spinner and what it does), failed,
// or still to come.
type Step struct {
	Label  string
	Detail string
	State  string // done, now, failed, todo
	Took   time.Duration
}

var spin = []string{"⣾", "⣽", "⣻", "⢿", "⡿", "⣟", "⣯", "⣷"}

// Steps draws a process's steps; frame turns the spinner.
func Steps(steps []Step, frame int) string {
	var b strings.Builder
	for _, s := range steps {
		var mark, label string
		switch s.State {
		case "done":
			mark, label = Success.Render("✓"), Text.Render(s.Label)
		case "now":
			mark, label = Warning.Render(spin[frame%len(spin)]), Title.Render(s.Label)
		case "failed":
			mark, label = Danger.Render("✕"), Title.Render(s.Label)
		default:
			mark, label = Subtle.Render("·"), Subtle.Render(s.Label)
		}
		line := "  " + mark + " " + label
		if s.Detail != "" {
			line += "  " + Muted.Render(s.Detail)
		}
		if s.Took >= 100*time.Millisecond {
			line += "  " + Subtle.Render(Took(s.Took))
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

// Took is a duration as a person reads it: 0.4s, 12s, 2m 05s.
func Took(d time.Duration) string {
	switch {
	case d < 10*time.Second:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Round(time.Second).Seconds()))
	}
	d = d.Round(time.Second)
	return fmt.Sprintf("%dm %02ds", int(d/time.Minute), int(d%time.Minute/time.Second))
}

// Live redraws a few lines in place (a process's steps) until Stop; the spinner turns on its own.
// Only for a terminal: the cli package draws plain lines anywhere else.
type Live struct {
	mu     sync.Mutex
	w      io.Writer
	width  func() int
	render func(frame int) string
	lines  int
	frame  int
	done   chan struct{}
	once   sync.Once
}

func NewLive(w io.Writer, width func() int, render func(frame int) string) *Live {
	l := &Live{w: w, width: width, render: render, done: make(chan struct{})}
	_, _ = io.WriteString(w, "\x1b[?25l") // no cursor blinking over the spinner
	l.Refresh()
	go func() {
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-l.done:
				return
			case <-t.C:
				l.mu.Lock()
				l.frame++
				l.draw()
				l.mu.Unlock()
			}
		}
	}()
	return l
}

// Refresh draws again now, after what render reads has changed.
func (l *Live) Refresh() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.draw()
}

func (l *Live) draw() {
	s := strings.TrimRight(l.render(l.frame), "\n")
	w := l.width()
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if w > 0 && ansi.StringWidth(line) >= w {
			lines[i] = ansi.Truncate(line, w-1, "…") // a wrapped line would throw the count off
		}
	}
	// Cursor moves go out as they are; only the drawing passes through the colour writer.
	if l.lines > 0 {
		_, _ = fmt.Fprintf(l.w, "\x1b[%dF", l.lines)
	}
	_, _ = io.WriteString(l.w, "\x1b[J")
	_, _ = lipgloss.Fprint(l.w, strings.Join(lines, "\n")+"\n")
	l.lines = len(lines)
}

// Stop draws the last frame, then final (what stays on screen) in its place.
func (l *Live) Stop(final string) {
	l.once.Do(func() {
		close(l.done)
		l.mu.Lock()
		defer l.mu.Unlock()
		l.render = func(int) string { return final }
		if final == "" {
			if l.lines > 0 {
				_, _ = io.WriteString(l.w, fmt.Sprintf("\x1b[%dF\x1b[J", l.lines))
			}
		} else {
			l.draw()
		}
		_, _ = io.WriteString(l.w, "\x1b[?25h")
	})
}
