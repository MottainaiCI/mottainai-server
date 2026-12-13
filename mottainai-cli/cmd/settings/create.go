/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package settingcmd

import (
	"fmt"
	"log"
	"os"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
)

func newSettingCreateCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "create <key> <value>",
		Short: "Create a new setting",
		Args:  cobra.RangeArgs(2, 2),

		// TODO: PreRun check of minimal args if --json is not present
		Run: func(cmd *cobra.Command, args []string) {
			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			dat := make(map[string]interface{})

			if len(args) != 2 {
				log.Fatalln("You need to define akey and a value to create")
			}
			dat["key"] = args[0]
			dat["value"] = args[1]

			res, err := fetcher.SettingCreate(dat)
			tools.CheckError(err)
			tools.PrintResponse(res)
		},
	}

	return cmd
}
