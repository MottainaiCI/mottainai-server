/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package user

import (
	"encoding/json"
	"fmt"
	"log"
	"os"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"

	cobra "github.com/spf13/cobra"
)

func newUserShowCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "show <id>",
		Short: "Display user information",
		Args:  cobra.OnlyValidArgs,
		// TODO: PreRun check of minimal args if --json is not present
		Run: func(cmd *cobra.Command, args []string) {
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

			var t *user.User
			req := &schema.Request{
				Route: v1.Schema.GetUserRoute("show"),
				Options: map[string]interface{}{
					":id": id,
				},
				Target: &t,
			}

			err = fetcher.Handle(req)
			if err != nil {
				log.Fatalln("error:", err)
			}
			b, err := json.MarshalIndent(t, "", "  ")
			if err != nil {
				log.Fatalln("error:", err)
			}
			fmt.Println(string(b))
		},
	}
	var flags = cmd.Flags()
	flags.String("type", "t", "Set the user id permission to the type ( e.g 'user' or 'admin')")

	return cmd
}
