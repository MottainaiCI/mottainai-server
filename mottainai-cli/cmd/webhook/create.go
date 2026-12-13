/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package webhook

import (
	"fmt"
	"log"
	"os"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
)

func newWebHookCreateCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "create github|gitlab|gitea|forgejo [OPTIONS]",
		Short: "Create a new webhook",
		Args:  cobra.RangeArgs(0, 1),
		// TODO: PreRun check of minimal args if --json is not present
		Run: func(cmd *cobra.Command, args []string) {
			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			if len(args) == 0 {
				log.Fatalln("You need to define a webhook type: github|gitlab|gitea|forgejo")
			}
			webtype := args[0]
			res, err := fetcher.WebHookCreate(webtype)
			tools.PrintResponse(res)
			if err != nil {
				log.Fatalln(err)
			}

			if len(res.Error) > 0 {
				os.Exit(1)
			}
		},
	}

	return cmd
}
