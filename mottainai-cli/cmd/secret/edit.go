/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package secret

import (
	"fmt"
	"io/ioutil"
	"log"
	"os"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
)

func newSecretEditCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "edit <id> <key> [<value>|-f file]",
		Short: "Edit a secret",
		Args:  cobra.RangeArgs(2, 3),

		PreRun: func(cmd *cobra.Command, args []string) {
			if len(args) == 2 && cmd.Flag("from-file").Value.String() == "" {
				log.Fatalln("Missing value or --from-file option")
			} else if len(args) < 2 {
				cmd.Help()
				os.Exit(0)
			}
		},
		Run: func(cmd *cobra.Command, args []string) {
			var err error
			var content []byte
			var value string

			id := args[0]
			key := args[1]

			if len(args) > 2 {
				value = args[2]
			} else {
				// Read value from file
				content, err = ioutil.ReadFile(cmd.Flag("from-file").Value.String())
				if err != nil {
					log.Fatalln("Error on read file ", err)
				}
				value = string(content)
			}

			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}
			dat := make(map[string]interface{})

			dat["key"] = key
			dat["value"] = value
			dat["id"] = id

			res, err := fetcher.SecretEdit(dat)
			tools.CheckError(err)
			tools.PrintResponse(res)
		},
	}

	var pflags = cmd.PersistentFlags()
	pflags.StringP("from-file", "f", "", "Read value from file.")

	return cmd
}
