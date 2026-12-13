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
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	cobra "github.com/spf13/cobra"
)

func newTokenCreateCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "create [--name <name>] [--expires <duration|RFC3339|never>]",
		Short: "Create a new API token (the key is printed only now)",
		Long: `Create a new API token of the user.

The validity is a duration (e.g. 720h, 90d), a RFC3339 date or "never".
Without --expires the default of the server is used (web.token_default_ttl);
the server could limit the validity (web.token_max_ttl).

With --org the token acts only on the resources of the organization (with
--project only on the project): it never has the superadmin profile. The
schedulers use a token of the organization created by a manager.
With --access read the token permits only the read requests.

  $ mottainai-cli token create --name sched --org acme --expires 365d
  $ mottainai-cli token create --name ci-read --org acme --project web --access read`,
		Args: cobra.OnlyValidArgs,
		// TODO: PreRun check of minimal args if --json is not present
		Run: func(cmd *cobra.Command, args []string) {
			var err error
			jsonOutput, _ := cmd.Flags().GetBool("json")

			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			name, _ := cmd.Flags().GetString("name")
			desc, _ := cmd.Flags().GetString("description")
			expires, _ := cmd.Flags().GetString("expires")
			org, _ := cmd.Flags().GetString("org")
			project, _ := cmd.Flags().GetString("project")
			access, _ := cmd.Flags().GetString("access")
			res, err := client.TokenCreateWithOptions(fetcher, client.TokenOptions{
				Name: name, Description: desc, Expires: expires,
				Organization: org, Project: project, Access: access,
			})
			tools.CheckError(err)

			if jsonOutput {
				data, _ := json.Marshal(res)
				fmt.Println(string(data))
			} else {
				tools.PrintResponse(res)
			}
		},
	}

	var flags = cmd.Flags()
	flags.Bool("json", false, "JSON output")
	flags.StringP("name", "n", "", "Name of the token")
	flags.StringP("description", "d", "", "Description of the token")
	flags.StringP("expires", "e", "", "Validity: a duration (720h, 90d), a RFC3339 date or never")
	flags.String("org", "", "Organization of the token (scope)")
	flags.String("project", "", "Project of the token (scope, requires --org)")
	flags.String("access", "read-write", "Access: read or read-write")

	return cmd
}
