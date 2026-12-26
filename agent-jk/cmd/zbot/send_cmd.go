package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	c "zbot/daemon/apiclient"
)

func newSendCmd(api apiProvider) *cobra.Command {
	var sessionID, modelRef string
	cmd := &cobra.Command{
		Use:   "send <message...>",
		Short: "Send a message or `$<agent> <prompt>` command and stream the reply (POST /api/chat/send)",
		Args:  cobra.MinimumNArgs(1),
		RunE: runE(api, func(ctx context.Context, cmd *cobra.Command, args []string, a API) error {
			text := strings.TrimSpace(strings.Join(args, " "))
			if text == "" {
				return usageError{fmt.Errorf("message must not be empty")}
			}
			model := strings.TrimSpace(modelRef)
			if model == "" {
				var err error
				model, err = a.FirstModel(ctx)
				if err != nil {
					return err
				}
			}
			sid := strings.TrimSpace(sessionID)
			if sid == "" {
				sid = "default"
			}
			frames, errs, cancel, err := a.StreamChat(ctx, model, sid, text)
			if err != nil {
				return err
			}
			defer cancel()
			wroteDelta := false
			var exchangeErrCode, exchangeErr string
			var fallbackText string
			for f := range frames {
				switch f.Event {
				case "chat_delta":
					var d c.ChatDelta
					if json.Unmarshal([]byte(f.Data), &d) == nil && d.Kind == c.Content && d.Text != "" {
						if _, err := fmt.Fprint(cmd.OutOrStdout(), d.Text); err != nil {
							return err
						}
						wroteDelta = true
					}
				case "chat_exchange":
					var ex c.ChatExchange
					if json.Unmarshal([]byte(f.Data), &ex) == nil {
						if ex.Error != nil && ex.Error.Message != "" {
							exchangeErr = ex.Error.Message
							exchangeErrCode = string(ex.Error.Code)
						}
						for i := len(ex.Messages) - 1; i >= 0; i-- {
							if string(ex.Messages[i].Role) == "assistant" && ex.Messages[i].Content != "" {
								fallbackText = ex.Messages[i].Content
								break
							}
						}
					}
				}
			}
			if serr := <-errs; serr != nil {
				return serr
			}
			if !wroteDelta && fallbackText != "" {
				if _, err := fmt.Fprint(cmd.OutOrStdout(), fallbackText); err != nil {
					return err
				}
				wroteDelta = true
			}
			if wroteDelta {
				if _, err := fmt.Fprintln(cmd.OutOrStdout()); err != nil {
					return err
				}
			}
			if exchangeErr != "" {
				code := exchangeErrCode
				if code == "" {
					code = "exchange_error"
				}
				return &APIError{Code: code, Message: exchangeErr}
			}
			return nil
		}),
	}
	cmd.Flags().StringVar(&sessionID, "session", "default", "session id (default: default)")
	cmd.Flags().StringVar(&modelRef, "model", "", "provider/model-id (default: first model in catalog)")
	return cmd
}
