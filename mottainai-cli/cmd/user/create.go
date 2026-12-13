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
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"

	cobra "github.com/spf13/cobra"
)

func newUserCreateCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "create --name [user] --email [email] --password [password] [OPTIONS]",
		Short: "Create a user",
		Args:  cobra.OnlyValidArgs,
		Run: func(cmd *cobra.Command, args []string) {
			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}
			dat := make(map[string]interface{})
			u := &user.UserForm{}

			name, err := cmd.Flags().GetString("name")
			tools.CheckError(err)
			email, err := cmd.Flags().GetString("email")
			tools.CheckError(err)
			password, err := cmd.Flags().GetString("password")
			tools.CheckError(err)

			if name == "" {
				log.Fatalln("Missing mandatory parameter name")
			}
			if email == "" {
				log.Fatalln("Missing mandatory parameter email")
			}
			if password == "" {
				log.Fatalln("Missing mandatory parameter password")
			}

			u.Name = name
			u.Email = email
			u.Password = password

			dat = u.ToMap()

			res, err := fetcher.UserCreate(dat)
			tools.CheckError(err)
			tools.PrintResponse(res)
		},
	}

	var flags = cmd.Flags()
	flags.String("email", "", "Email of the user")
	flags.String("name", "", "Name of the user")
	flags.String("password", "", "Password of the user")

	return cmd
}
