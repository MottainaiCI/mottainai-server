/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package token

import (
	"fmt"
	"os"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	token "github.com/MottainaiCI/mottainai-server/pkg/token"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	cobra "github.com/spf13/cobra"
)

func tokenStatus(t token.Token) string {
	if t.Expired {
		return "expired"
	}
	return "valid"
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func newTokenListCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "list [OPTIONS]",
		Short: "List the API tokens (without the keys)",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}
			tlist, err := client.TokenList(fetcher)
			tools.CheckError(err)

			if quiet, _ := cmd.Flags().GetBool("quiet"); quiet {
				for _, i := range tlist {
					fmt.Println(i.ID)
				}
				return
			}

			table := ui.NewTable("ID", "Name", "Key", "User", "Created", "Expires", "Last used", "Status")
			for _, t := range tlist {
				expires := t.ExpiresAt
				if expires == "" {
					expires = "never"
				}
				table.Append(t.ID, orDash(t.Name), orDash(t.KeyHint), t.UserId,
					orDash(t.CreatedTime), expires, orDash(t.LastUsed), tokenStatus(t))
			}
			table.Render()
		},
	}

	var flags = cmd.Flags()
	flags.BoolP("quiet", "q", false, "Quiet Output")

	return cmd
}
