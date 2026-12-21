package cli

import (
	"fmt"
	"os"
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"

	"github.com/servera-build/servera/internal/cli/tui"
)

// Screens for people (ADR 0092). A command draws one when its output goes to a terminal; piped,
// with --json, or from the MCP server it prints the plain text scripts read. Colours pass through
// a writer that shows what the terminal can, and none under NO_COLOR.

var uiOnce sync.Once

// ui picks light or dark tokens once, from SERVERA_THEME or by asking the terminal.
func ui() {
	uiOnce.Do(func() {
		switch strings.ToLower(os.Getenv("SERVERA_THEME")) {
		case "light":
			tui.Init(false)
		case "dark":
			tui.Init(true)
		default:
			if isTTY(os.Stdin) && isTTY(os.Stdout) {
				tui.Init(lipgloss.HasDarkBackground(os.Stdin, os.Stdout))
			}
		}
	})
}

// forPeople says stdout is a terminal a person reads: draw the screen, not the plain text.
func forPeople() bool { return isTTY(os.Stdout) && os.Getenv("TERM") != "dumb" }

// moving says the terminal can take a screen that redraws itself (a spinner, steps).
func moving() bool { return forPeople() && isTTY(os.Stderr) }

// show prints a screen on stdout; showErr on stderr (progress, prompts).
func show(s string) {
	ui()
	tui.Println(os.Stdout, s)
}

func showErr(s string) {
	ui()
	tui.Println(os.Stderr, s)
}

func termWidth() int {
	if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 {
		return w
	}
	if w, _, err := term.GetSize(int(os.Stderr.Fd())); err == nil && w > 0 {
		return w
	}
	return 0
}

// headerRow says rows[0] is a table's header: every cell, without its colour, in capitals.
func headerRow(row []string) bool {
	if len(row) == 0 {
		return false
	}
	for _, c := range row {
		p := ansi.Strip(c)
		if p == "" || p != strings.ToUpper(p) {
			return false
		}
	}
	return true
}

// hostOf is an installation's address without its scheme, as a screen's header says it.
func hostOf(url string) string {
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(url, "https://"), "http://"), "/")
}

// plural says a count with its noun: 1 service, 3 services.
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
