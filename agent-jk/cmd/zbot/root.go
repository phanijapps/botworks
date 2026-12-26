package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

// NewRootCmd builds `zbot [--address URL] <command>`. The address comes
// from the flag, else ZBOT_ADDRESS, else the daemon's documented default
// bind; the client is built once and shared by every subcommand.
func NewRootCmd() *cobra.Command {
	var api API
	root := rootCmd(func() API { return api })
	root.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		addr, err := resolveAddress(root.PersistentFlags().Lookup("address").Value.String(), os.Getenv("ZBOT_ADDRESS"))
		if err != nil {
			return usageError{err}
		}
		a, err := newGenAPI(addr)
		if err != nil {
			return err
		}
		api = a
		return nil
	}
	return root
}

// rootCmd builds the command tree over an API provider (tests inject a fake).
func rootCmd(api apiProvider) *cobra.Command {
	root := &cobra.Command{
		Use:           "zbot",
		Short:         productName + " terminal client — a contract-only view of the zbotd daemon",
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.SetFlagErrorFunc(func(c *cobra.Command, err error) error { return usageError{err} })
	root.PersistentFlags().String("address", "", "the daemon's base URL (default: $ZBOT_ADDRESS, else "+defaultAddress+")")
	root.AddCommand(
		newHealthCmd(api),
		newAgentsCmd(api),
		newSendCmd(api),
		newSessionsCmd(api),
		newWardsCmd(api),
		newPrefsCmd(api),
		newDaemonCmd(api),
		newConnectorLifecycleCmd(api),
		newTUICmd(api),
		newStdioCmd(api),
	)
	return root
}

// resolveAddress applies the precedence and normalizes the URL.
func resolveAddress(flag, env string) (string, error) {
	raw := strings.TrimSpace(flag)
	if raw == "" {
		raw = strings.TrimSpace(env)
	}
	chosen := raw
	if raw == "" {
		return defaultAddress, nil
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("not a daemon address: %q (want host[:port] or http://host[:port])", chosen)
	}
	return strings.TrimRight(u.String(), "/"), nil
}

var errNoAPI = errors.New("zbot: the client was not built (a programming error)")
