package server

import (
	"fmt"
	"maps"
	"strconv"

	"github.com/servera-build/servera/internal/compose"
	"github.com/servera-build/servera/internal/model"
)

// fillOwn puts the service's variables in place of ${{NAME}} in a text that no shell reads. what is the text's
// name in the error, which says the reference and never what a variable holds.
func fillOwn(what, text string, env map[string]string) (string, error) {
	var wrong error
	if ref := brokenRefRe.FindString(refRe.ReplaceAllString(text, " ")); ref != "" {
		wrong = fmt.Errorf("the %s uses %s, which is not the name of a variable: write ${{NAME}}, with letters, digits and _", what, ref)
	}
	filled := refRe.ReplaceAllStringFunc(text, func(ref string) string {
		m := refRe.FindStringSubmatch(ref)
		v, ok := env[m[2]]
		if wrong == nil && (m[1] != "" || !ok) {
			wrong = fmt.Errorf("the %s uses %s, which is not a variable of this service: add one under Variables and write ${{NAME}}", what, ref)
		}
		return v
	})
	return filled, wrong
}

// startArgs are the arguments a deployment starts with (ADR 0132), as its container gets them. The error is of the
// first that uses what the service does not have, and fails the deployment. A function and a request have none: they
// start with what Servera gives them, whatever a source before that left in the settings.
func (d Deployment) startArgs(env map[string]string) (filled []string, wrong error) {
	args := d.Config.Deploy.Args()
	if len(args) == 0 || d.Source.Bundle != "" || d.sendsRequest() {
		return nil, nil
	}
	// The container is told its port also where that is a setting (loadClusterSnapshot).
	known := map[string]string{"PORT": strconv.Itoa(servicePort(d.Config.Networking.Port, env))}
	maps.Copy(known, env)
	for _, a := range args {
		text, err := fillOwn("start command", a, known)
		if wrong == nil {
			wrong = err
		}
		filled = append(filled, text)
	}
	return filled, wrong
}

// startText is a service's start command as text, also where it is a list.
func startText(d model.DeployConfig) string {
	if args := d.Args(); len(args) > 0 {
		return compose.ShellCommand(args)
	}
	return d.StartCommand
}

// argsFor gives start arguments to an agent: as they are, or to one that is older than they are as the shell
// command that Servera made of them before.
func argsFor(command, args []string, knows bool) ([]string, []string) {
	if len(args) == 0 || knows {
		return command, args
	}
	return []string{compose.ShellCommand(args)}, nil
}
