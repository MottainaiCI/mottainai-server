/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package settingcmd

import (
	"fmt"
	"log"
	"os"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	cobra "github.com/spf13/cobra"
)

func newSettingListCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "list [OPTIONS]",
		Short: "List settings",
		Args:  cobra.OnlyValidArgs,
		Run: func(cmd *cobra.Command, args []string) {
			var tlist []setting.Setting
			var setting_table [][]string
			var quiet bool

			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			req := &schema.Request{
				Route:  v1.Schema.GetSettingRoute("show_all"),
				Target: &tlist,
			}

			err = fetcher.Handle(req)
			if err != nil {
				if req.Response != nil {
					fmt.Println("ERROR: ", req.Response.StatusCode)
					fmt.Println(string(req.ResponseRaw))
				}

				log.Fatalln("error:", err)
			}

			quiet, err = cmd.Flags().GetBool("quiet")
			tools.CheckError(err)

			if quiet {
				for _, i := range tlist {
					fmt.Println(i.Key, i.Value)
				}
				return
			}

			for _, i := range tlist {
				setting_table = append(setting_table, []string{i.ID, i.Key, i.Value})
			}

			table := ui.NewTable("ID", "Key", "Value")

			for _, v := range setting_table {
				table.Append(v...)
			}
			table.Render()

		},
	}

	var flags = cmd.Flags()
	flags.BoolP("quiet", "q", false, "Quiet Output")

	return cmd
}
