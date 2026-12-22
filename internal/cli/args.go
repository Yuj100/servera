package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// takes is what a command wants after its name: from min to max arguments, or any number from min
// where max is 0. Too few asks for what is missing, with the command as it should be and, where it is
// one of several, the command that lists them.
func takes(min, max int, question string, lister ...string) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		how := cmd.CommandPath()
		if _, rest, ok := strings.Cut(cmd.Use, " "); ok {
			how += " " + rest
		}
		switch {
		case len(args) < min:
			missing := question + " " + how
			if len(lister) > 0 {
				missing += "; " + lister[0] + " lists them"
			}
			return errors.New(missing)
		case max > 0 && len(args) > max:
			return fmt.Errorf("too many words: %s (a name with spaces goes in quotes)", how)
		}
		return nil
	}
}

// noWords is what every command wants that says nothing else (NewRoot): a word that is ignored may be the
// name of the service somebody meant, while the command acts on the linked one.
func noWords(cmd *cobra.Command, args []string) error {
	if len(args) == 0 {
		return nil
	}
	how := cmd.CommandPath()
	if f := cmd.Flags().Lookup("service"); f != nil {
		return fmt.Errorf("%s takes no name after it; name the service with -s: %s -s %s", how, how, quoted(args[0]))
	}
	return fmt.Errorf("%s takes nothing after it, not %q", how, args[0])
}

// named takes the word after a command as what its flag names: `servera restart api` is
// `servera restart -s api`.
func named(ref *string, args []string) error {
	if len(args) == 0 {
		return nil
	}
	if *ref != "" && !strings.EqualFold(*ref, args[0]) {
		return fmt.Errorf("which one: %s or %s?", *ref, args[0])
	}
	*ref = args[0]
	return nil
}

// quoted is a name as a shell takes it.
func quoted(name string) string {
	if strings.ContainsAny(name, " '\"$`\\") {
		return "'" + strings.ReplaceAll(name, "'", `'\''`) + "'"
	}
	return name
}

// wholeID finds the one id that begins with what was typed: the dashboard and the lists show the first
// eight characters. A whole id is not looked up.
func wholeID(typed, what, lister string, ids func() ([]string, error)) (string, error) {
	compact := func(id string) string { return strings.ToLower(strings.ReplaceAll(id, "-", "")) }
	if len(compact(typed)) == 32 {
		return typed, nil
	}
	all, err := ids()
	if err != nil {
		return "", err
	}
	var found []string
	for _, id := range all {
		if strings.HasPrefix(compact(id), compact(typed)) {
			found = append(found, id)
		}
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("no %s %s: %s shows them", what, typed, lister)
	case 1:
		return found[0], nil
	}
	return "", fmt.Errorf("%s is the beginning of %d %ss; type more of it (%s shows them)", typed, len(found), what, lister)
}

func idsOf[T any](list []T, id func(T) string) []string {
	out := make([]string, len(list))
	for i, x := range list {
		out[i] = id(x)
	}
	return out
}

// which wants one of the things that lister lists.
func which(lister string) cobra.PositionalArgs { return takes(1, 1, "which one?", lister) }
