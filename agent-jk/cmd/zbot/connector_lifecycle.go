package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/spf13/cobra"
	c "zbot/daemon/apiclient"
)

func newConnectorLifecycleCmd(api apiProvider) *cobra.Command {
	root := &cobra.Command{Use: "connectors", Short: "Inspect and apply local connector lifecycle operations"}
	var hard, cleanup bool
	preview := &cobra.Command{Use: "preview ACTION SCOPE TARGET", Short: "Preview disable, app enable, disconnect, app removal, uninstall, or purge",
		Args: cobra.ExactArgs(3), RunE: func(cmd *cobra.Command, args []string) error {
			client, editor, err := localConnectorOperator(api().Address())
			if err != nil {
				return err
			}
			input := c.ConnectorLifecycleInput{
				Action: c.ConnectorLifecycleAction(args[0]), Scope: c.ConnectorLifecycleScope(args[1]), TargetId: args[2],
				HardRevoke: &hard, ProviderCleanup: &cleanup,
			}
			response, err := client.PreviewConnectorLifecycleWithResponse(cmd.Context(), input, editor)
			if err != nil {
				return err
			}
			if response.JSON200 == nil {
				return apiErr(status(response.HTTPResponse), response.Body)
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(response.JSON200)
		}}
	preview.Flags().BoolVar(&hard, "hard-revoke", false, "End begun leases and refuse all later worker reports")
	preview.Flags().BoolVar(&cleanup, "provider-cleanup", false, "Approve cleanup of scoped provider resources")
	apply := &cobra.Command{Use: "apply OPERATION_ID PREVIEW_FILE", Short: "Apply a saved preview or resume the same operation",
		Args: cobra.ExactArgs(2), RunE: func(cmd *cobra.Command, args []string) error {
			input, err := readConnectorPreview(cmd.InOrStdin(), args[1])
			if err != nil {
				return err
			}
			client, editor, err := localConnectorOperator(api().Address())
			if err != nil {
				return err
			}
			response, err := client.ApplyConnectorLifecycleWithResponse(cmd.Context(), args[0], input, editor)
			if err != nil {
				return err
			}
			if response.JSON200 == nil {
				return apiErr(status(response.HTTPResponse), response.Body)
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(response.JSON200)
		}}
	show := &cobra.Command{Use: "status OPERATION_ID", Short: "Read a local cutoff, provider cleanup, and unresolved jobs",
		Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
			client, editor, err := localConnectorOperator(api().Address())
			if err != nil {
				return err
			}
			response, err := client.GetConnectorLifecycleWithResponse(cmd.Context(), args[0], editor)
			if err != nil {
				return err
			}
			if response.JSON200 == nil {
				return apiErr(status(response.HTTPResponse), response.Body)
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(response.JSON200)
		}}
	settle := &cobra.Command{Use: "settle OPERATION_ID JOB_ID EVIDENCE_FILE", Short: "Settle an unknown reply using verified provider evidence",
		Args: cobra.ExactArgs(3), RunE: func(cmd *cobra.Command, args []string) error {
			input, err := readConnectorJSON[c.ConnectorLifecycleEvidence](cmd.InOrStdin(), args[2])
			if err != nil {
				return err
			}
			client, editor, err := localConnectorOperator(api().Address())
			if err != nil {
				return err
			}
			response, err := client.SettleConnectorLifecycleOutcomeWithResponse(cmd.Context(), args[0], args[1], input, editor)
			if err != nil {
				return err
			}
			if response.JSON200 == nil {
				return apiErr(status(response.HTTPResponse), response.Body)
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(response.JSON200)
		}}
	root.AddCommand(preview, apply, show, settle, newConnectorSetupCmd(api))

	return root
}

func localConnectorOperator(address string) (*c.ClientWithResponses, c.RequestEditorFn, error) {
	target, err := url.Parse(address)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") ||
		(target.Hostname() != "localhost" && !net.ParseIP(target.Hostname()).IsLoopback()) {
		return nil, nil, errors.New("connector operator commands require a loopback daemon address")
	}
	token := os.Getenv("ZBOT_API_TOKEN")
	if token == "" {
		return nil, nil, errors.New("set ZBOT_API_TOKEN to the daemon operator token")
	}
	client, err := c.NewClientWithResponses(address, c.WithHTTPClient(&http.Client{
		Timeout:       20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}))
	editor := func(_ context.Context, request *http.Request) error {
		request.Header.Set("Authorization", "Bearer "+token)
		return nil
	}
	return client, editor, err
}

func readConnectorPreview(stdin io.Reader, path string) (c.ConnectorLifecycleApply, error) {
	plan, err := readConnectorJSON[c.ConnectorLifecyclePreview](stdin, path)
	if err != nil {
		return c.ConnectorLifecycleApply{}, err
	}
	if plan.Revision == "" {
		return c.ConnectorLifecycleApply{}, errors.New("expected the JSON returned by connectors preview")
	}
	return c.ConnectorLifecycleApply{Input: plan.Input, Revision: plan.Revision}, nil
}

func readConnectorJSON[T any](stdin io.Reader, path string) (value T, err error) {
	reader := stdin
	if path != "-" {
		file, err := os.Open(path)
		if err != nil {
			return value, err
		}
		defer file.Close()
		reader = file
	}
	const inputLimit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(reader, inputLimit+1))
	if err != nil {
		return value, err
	}
	if len(data) > inputLimit || json.Unmarshal(data, &value) != nil {
		return value, errors.New("expected bounded JSON connector input")
	}
	return value, nil
}
