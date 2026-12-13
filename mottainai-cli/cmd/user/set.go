/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package user

import (
	"fmt"
	"log"
	"os"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	event "github.com/MottainaiCI/mottainai-server/pkg/event"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
)

func newUserSetCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "set [OPTIONS]",
		Short: "Set/unset the superadmin profile of an user",
		Long: `Set the profile of an user: admin (superadmin) or user (removes the
superadmin profile; the last superadmin can't be removed). Only a
superadmin can change the profiles. The manager profile is automatic: an
user is a manager while it's manager of an organization.`,
		Args: cobra.OnlyValidArgs,
		// TODO: PreRun check of minimal args if --json is not present
		Run: func(cmd *cobra.Command, args []string) {
			var err error
			var res event.APIResponse
			t, err := cmd.Flags().GetString("type")

			if len(args) == 0 {
				log.Fatalln("You need to define a user id")
			}

			id := args[0]
			if len(id) == 0 {
				log.Fatalln("You need to define a user id")
			}

			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}
			switch t {
			case "admin":
				res, err = fetcher.UserSet(id, "admin")
			case "user":
				res, err = fetcher.UserUnset(id, "admin")
			default:
				log.Fatalln("Invalid type " + t + ": use admin or user")
			}

			tools.CheckError(err)
			tools.PrintResponse(res)
		},
	}
	var flags = cmd.Flags()
	flags.StringP("type", "t", "", "Profile of the user: admin (superadmin) or user")

	return cmd
}
