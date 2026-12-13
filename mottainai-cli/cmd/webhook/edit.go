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

func newWebHookEditCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "edit <id> <key> <value>",
		Short: "Edit a webhook",
		//Args:  cobra.OnlyValidArgs,

		Args: cobra.RangeArgs(3, 3),
		// TODO: PreRun check of minimal args if --json is not present
		Run: func(cmd *cobra.Command, args []string) {
			var err error

			id := args[0]
			key := args[1]
			value := args[2]

			dat := make(map[string]interface{})

			if len(args) != 3 {
				log.Fatalln("You need to define a webhook id and a key and a value to update")
			}
			dat["key"] = key
			dat["value"] = value
			dat["id"] = id

			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}
			res, err := fetcher.WebHookEdit(dat)
			tools.CheckError(err)
			tools.PrintResponse(res)
		},
	}

	return cmd
}
