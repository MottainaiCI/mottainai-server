/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package token

import (
	"encoding/json"
	"fmt"
	"os"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	cobra "github.com/spf13/cobra"
)

func newTokenRenewCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "renew <token-id> [--expires <duration|RFC3339|never>]",
		Short: "Change the validity of an API token (also an expired one)",
		Long: `Change the expiration of an API token: a duration from now (e.g. 720h,
90d), a RFC3339 date or "never". Without --expires the default of the server
is used. The server could limit the validity (web.token_max_ttl).`,
		Args: cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}
			expires, _ := cmd.Flags().GetString("expires")
			t, err := client.TokenRenew(fetcher, args[0], expires)
			if err != nil {
				fmt.Fprintln(os.Stderr, "Error:", err.Error())
				os.Exit(1)
			}
			if j, _ := cmd.Flags().GetBool("json"); j {
				data, _ := json.Marshal(t)
				fmt.Println(string(data))
				return
			}
			if t.ExpiresAt == "" {
				fmt.Printf("Token %s: no expiration.\n", t.ID)
			} else {
				fmt.Printf("Token %s: expires at %s.\n", t.ID, t.ExpiresAt)
			}
		},
	}
	cmd.Flags().StringP("expires", "e", "", "Validity: a duration (720h, 90d), a RFC3339 date or never")
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}
