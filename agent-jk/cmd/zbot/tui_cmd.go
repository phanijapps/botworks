package main

import (
	"github.com/spf13/cobra"

	"zbot/agent-jk/cmd/zbot/tui"
)

// newTUICmd wires `zbot tui [--session <id>]`: the terminal view over the
// same contract (tui-observe). The address comes from the root's flag; the
// program runs in the alt screen and quits on q / Ctrl-C.
func newTUICmd(api apiProvider) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "tui",
		Short: "The terminal view: sessions, the live thread, the composer (Bubbletea)",
		Args:  cobra.NoArgs,
	}
	var session string
	cmd.Flags().StringVar(&session, "session", "", "open straight into this session's thread")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		m := tui.New(api(), tui.Opts{Session: session})
		return tui.Run(cmd.Context(), m)
	}
	return cmd
}
