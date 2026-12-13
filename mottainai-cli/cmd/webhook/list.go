/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package webhook

import (
	"fmt"
	"os"
	"strconv"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	"github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	webhook "github.com/MottainaiCI/mottainai-server/pkg/webhook"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	cobra "github.com/spf13/cobra"
)

func newWebHookListCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "list [OPTIONS]",
		Short: "List webhooks",
		Args:  cobra.OnlyValidArgs,
		Run: func(cmd *cobra.Command, args []string) {
			var tlist []webhook.WebHook
			var task_table [][]string
			var quiet bool

			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			req := &schema.Request{
				Route:  v1.Schema.GetWebHookRoute("show_all"),
				Target: &tlist,
			}
			err = fetcher.Handle(req)
			tools.CheckError(err)

			quiet, err = cmd.Flags().GetBool("quiet")
			tools.CheckError(err)
			all, err := cmd.Flags().GetBool("all")
			tools.CheckError(err)

			if quiet {
				for _, i := range tlist {
					fmt.Println(i.ID)
				}
				return
			}

			for _, i := range tlist {
				if !all {
					task_table = append(task_table, []string{i.ID, i.Name, i.Key, i.URL, i.Type, i.OwnerId, strconv.FormatBool(i.HasPipeline()), strconv.FormatBool(i.HasTask()), i.Filter, i.Auth})
				} else {
					t, _ := i.ReadTask()
					p, _ := i.ReadPipeline()
					tstr := fmt.Sprintf("%#v", t)
					pstr := fmt.Sprintf("%#v", p)
					task_table = append(task_table, []string{i.ID, i.Name, i.Key, i.URL, i.Type, i.OwnerId, pstr, tstr, i.Filter, i.Auth})
				}
			}

			table := ui.NewTable("ID", "Name", "Key", "URL", "Type", "Owner", "Pipeline", "Task", "Filter", "Auth")

			for _, v := range task_table {
				table.Append(v...)
			}
			table.Render()

		},
	}

	var flags = cmd.Flags()
	flags.BoolP("quiet", "q", false, "Quiet Output")
	flags.BoolP("all", "a", false, "Full list")

	return cmd
}
