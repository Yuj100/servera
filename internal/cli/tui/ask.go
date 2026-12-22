package tui

import (
	"errors"
	"io"
	"strings"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
)

// Ask asks a person for one line of text; what is secret does not show while it is typed. An empty
// answer is an answer. Like Pick it draws on out, and leaves the question on screen.
func Ask(title, hint string, secret bool, in io.Reader, out io.Writer) (string, error) {
	var answer string
	field := huh.NewInput().Title(title).Value(&answer)
	if hint != "" {
		field = field.Description(hint)
	}
	if secret {
		field = field.EchoMode(huh.EchoModePassword)
	}
	err := huh.NewForm(huh.NewGroup(field)).
		WithTheme(huh.ThemeFunc(theme)).WithShowHelp(false).
		WithInput(in).WithOutput(out).Run()
	if errors.Is(err, huh.ErrUserAborted) {
		return "", ErrCancelled
	}
	if err != nil {
		return "", err
	}
	answer = strings.TrimSpace(answer)
	said := answer
	switch {
	case answer == "":
		said = "left empty"
	case secret:
		said = strings.Repeat("•", min(len(answer), 12))
	}
	_, _ = lipgloss.Fprintln(out, Subtle.Render(title+": ")+Title.Render(said))
	return answer, nil
}
