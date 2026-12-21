package tui

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// ErrCancelled is what Pick returns when the person backs out (Esc, Ctrl-C).
var ErrCancelled = errors.New("cancelled")

// Pick asks a person to choose one of items, with arrow keys and typing to filter; detail (may be
// nil) is said quietly beside each item. It draws on out (stderr), so stdout stays the command's.
func Pick(title string, items, detail []string, in io.Reader, out io.Writer) (int, error) {
	w := 0
	for _, it := range items {
		w = max(w, ansi.StringWidth(it))
	}
	opts := make([]huh.Option[int], len(items))
	for i, it := range items {
		label := it
		if i < len(detail) && detail[i] != "" {
			label += strings.Repeat(" ", w-ansi.StringWidth(it)+3) + Subtle.Render(detail[i])
		}
		opts[i] = huh.NewOption(label, i)
	}
	choice := -1
	sel := huh.NewSelect[int]().Title(title).Options(opts...).Value(&choice).Height(min(len(items)+2, 14))
	if len(items) > 8 {
		sel = sel.Description(Subtle.Render("Type / to filter"))
	}
	err := huh.NewForm(huh.NewGroup(sel)).
		WithTheme(huh.ThemeFunc(theme)).WithShowHelp(false).
		WithInput(in).WithOutput(out).Run()
	if errors.Is(err, huh.ErrUserAborted) {
		return -1, ErrCancelled
	}
	if err != nil {
		return -1, err
	}
	if choice < 0 {
		return -1, fmt.Errorf("nothing chosen")
	}
	// Leave the answer on screen, as a typed one would be.
	_, _ = lipgloss.Fprintln(out, Subtle.Render(title+": ")+Title.Render(items[choice]))
	return choice, nil
}

// theme is huh's form in the dashboard's colours.
func theme(isDark bool) *huh.Styles {
	t := huh.ThemeBase(isDark)
	t.Focused.Base = t.Focused.Base.BorderStyle(lipgloss.NormalBorder()).BorderForeground(border)
	t.Focused.Card = t.Focused.Base
	t.Focused.Title = t.Focused.Title.Foreground(fg).Bold(true)
	t.Focused.Description = t.Focused.Description.Foreground(subtle)
	t.Focused.SelectSelector = t.Focused.SelectSelector.Foreground(fg).SetString("› ")
	t.Focused.SelectedOption = t.Focused.SelectedOption.Foreground(fg).Bold(true)
	t.Focused.UnselectedOption = t.Focused.UnselectedOption.Foreground(muted)
	t.Focused.Option = t.Focused.Option.Foreground(muted)
	t.Focused.NextIndicator = t.Focused.NextIndicator.Foreground(subtle)
	t.Focused.PrevIndicator = t.Focused.PrevIndicator.Foreground(subtle)
	t.Focused.TextInput.Cursor = t.Focused.TextInput.Cursor.Foreground(fg)
	t.Focused.TextInput.Prompt = t.Focused.TextInput.Prompt.Foreground(subtle)
	t.Focused.TextInput.Placeholder = t.Focused.TextInput.Placeholder.Foreground(subtle)
	t.Blurred = t.Focused
	t.Blurred.Base = t.Blurred.Base.BorderStyle(lipgloss.HiddenBorder())
	t.Blurred.Card = t.Blurred.Base
	return t
}
