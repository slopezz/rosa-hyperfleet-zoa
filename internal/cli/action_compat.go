// Legacy root `zoa run` until boundary images ship a CLI with `zoa action run`.
// E2E and laptop TA use `zoa action …` against API; only in-boundary scripts still use `zoa run`.
// Remove this file after Konflux boundary image bump (grep: action_compat.go).

package cli

import (
	"strings"

	"github.com/spf13/cobra"
)

func newRunCommand(global *GlobalOptions) *cobra.Command {
	return newCompatRunCommand(global)
}

func newCompatRunCommand(global *GlobalOptions) *cobra.Command {
	cmd := newActionRunCommand(global)
	cmd.Use = "run <action> [flags]"
	patchCompatRunArgs(cmd)
	return cmd
}

func patchCompatRunArgs(cmd *cobra.Command) {
	orig := cmd.Args
	cmd.Args = func(c *cobra.Command, args []string) error {
		if len(args) == 0 {
			return orig(c, args)
		}
		err := orig(c, args)
		if err == nil {
			return nil
		}
		msg := strings.ReplaceAll(err.Error(), "zoa action run", "zoa run")
		return errCompat(msg)
	}
}

type errCompat string

func (e errCompat) Error() string { return string(e) }
