package main

import (
	"encoding/json"
	"net/http"

	"github.com/spf13/cobra"
	c "zbot/daemon/apiclient"
)

type setupCommand func(*cobra.Command, []string, *c.ClientWithResponses, c.RequestEditorFn) error

func newConnectorSetupCmd(api apiProvider) *cobra.Command {
	root := &cobra.Command{Use: "setup", Short: "Manage app settings and synthetic account authorization"}
	add := func(use, description string, n int, run setupCommand) {
		root.AddCommand(&cobra.Command{Use: use, Short: description, Args: cobra.ExactArgs(n), RunE: func(cmd *cobra.Command, args []string) error {
			client, auth, err := localConnectorOperator(api().Address())
			if err != nil {
				return err
			}
			return run(cmd, args, client, auth)
		}})
	}
	add("view SCOPE ID", "Read setup metadata and redacted status", 2, func(cmd *cobra.Command, args []string, client *c.ClientWithResponses, auth c.RequestEditorFn) error {
		reply, err := client.GetConnectorSetupWithResponse(cmd.Context(), args[0], args[1], auth)
		if err != nil {
			return err
		}
		return emitSetup(cmd, reply.JSON200, reply.HTTPResponse, reply.Body)
	})
	add("set SCOPE ID JSON_FILE", "Save declared ordinary settings", 3, func(cmd *cobra.Command, args []string, client *c.ClientWithResponses, auth c.RequestEditorFn) error {
		input, err := readConnectorJSON[c.ConnectorSetupSettings](cmd.InOrStdin(), args[2])
		if err != nil {
			return err
		}
		reply, err := client.PutConnectorSetupWithResponse(cmd.Context(), args[0], args[1], input, auth)
		if err != nil {
			return err
		}
		return emitSetup(cmd, reply.JSON200, reply.HTTPResponse, reply.Body)
	})
	add("secret SCOPE ID FIELD JSON_FILE", "Write a secret from a file or standard input", 4, func(cmd *cobra.Command, args []string, client *c.ClientWithResponses, auth c.RequestEditorFn) error {
		input, err := readConnectorJSON[c.ConnectorSetupSecretInput](cmd.InOrStdin(), args[3])
		if err != nil {
			return err
		}
		reply, err := client.PutConnectorSetupSecretWithResponse(cmd.Context(), args[0], args[1], args[2], input, auth)
		if err != nil {
			return err
		}
		return emitSetup(cmd, reply.JSON200, reply.HTTPResponse, reply.Body)
	})
	add("link CONNECTION", "Start a synthetic OAuth link or reconnect", 1, func(cmd *cobra.Command, args []string, client *c.ClientWithResponses, auth c.RequestEditorFn) error {
		reply, err := client.StartConnectorOAuthWithResponse(cmd.Context(), args[0], c.ConnectorOAuthOptions{}, auth)
		if err != nil {
			return err
		}
		return emitSetup(cmd, reply.JSON200, reply.HTTPResponse, reply.Body)
	})
	add("complete CONNECTION JSON_FILE", "Complete a bound OAuth redirect from a file or standard input", 2, func(cmd *cobra.Command, args []string, client *c.ClientWithResponses, auth c.RequestEditorFn) error {
		input, err := readConnectorJSON[c.ConnectorOAuthCompletion](cmd.InOrStdin(), args[1])
		if err != nil {
			return err
		}
		reply, err := client.CompleteConnectorOAuthWithResponse(cmd.Context(), args[0], input, auth)
		if err != nil {
			return err
		}
		return emitSetup(cmd, reply.JSON200, reply.HTTPResponse, reply.Body)
	})
	add("refresh CONNECTION", "Refresh a linked synthetic account", 1, func(cmd *cobra.Command, args []string, client *c.ClientWithResponses, auth c.RequestEditorFn) error {
		reply, err := client.RefreshConnectorOAuthWithResponse(cmd.Context(), args[0], c.ConnectorOAuthOptions{}, auth)
		if err != nil {
			return err
		}
		return emitSetup(cmd, reply.JSON200, reply.HTTPResponse, reply.Body)
	})
	add("revoke CONNECTION", "Revoke a local account link", 1, func(cmd *cobra.Command, args []string, client *c.ClientWithResponses, auth c.RequestEditorFn) error {
		reply, err := client.RevokeConnectorOAuthWithResponse(cmd.Context(), args[0], c.ConnectorOAuthOptions{}, auth)
		if err != nil {
			return err
		}
		return emitSetup(cmd, reply.JSON200, reply.HTTPResponse, reply.Body)
	})
	return root
}

func emitSetup[T any](cmd *cobra.Command, value *T, res *http.Response, body []byte) error {
	if value == nil {
		return apiErr(status(res), body)
	}
	return json.NewEncoder(cmd.OutOrStdout()).Encode(value)
}
