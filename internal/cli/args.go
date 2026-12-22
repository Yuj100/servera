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

// which wants one of the things that lister lists.
func which(lister string) cobra.PositionalArgs { return takes(1, 1, "which one?", lister) }
