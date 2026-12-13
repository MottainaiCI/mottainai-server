/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package plan

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	citasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
	cobra "github.com/spf13/cobra"
)

func newPlanListCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "list [OPTIONS]",
		Short: "List plans",
		Args:  cobra.OnlyValidArgs,
		Run: func(cmd *cobra.Command, args []string) {
			var err error
			var tlist []citasks.Plan
			var task_table [][]string
			var quiet bool

			jsonOutput, _ := cmd.Flags().GetBool("json")
			quiet, _ = cmd.Flags().GetBool("quiet")

			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			req := &schema.Request{
				Route:  v1.Schema.GetTaskRoute("plan_list"),
				Target: &tlist,
			}
			err = fetcher.Handle(req)
			tools.CheckError(err)

			sort.Slice(tlist[:], func(i, j int) bool {
				return tlist[i].CreatedTime > tlist[j].CreatedTime
			})

			tools.CheckError(err)

			if jsonOutput {
				data, _ := json.Marshal(tlist)
				fmt.Println(string(data))
			} else {
				if quiet {
					for _, i := range tlist {
						fmt.Println(i.ID)
					}
					return
				}

				for _, i := range tlist {
					task_table = append(task_table, []string{i.ID, i.Planned, i.Namespace, i.TagNamespace, i.Source, i.Directory})
				}

				table := ui.NewTable(
					"ID", "Planned", "From Namespace", "Tag to", "Source", "Dir",
				)

				for _, v := range task_table {
					table.Append(v...)
				}
				table.Render()
			}

		},
	}

	var flags = cmd.Flags()
	flags.BoolP("quiet", "q", false, "Quiet Output")
	flags.Bool("json", false, "JSON output")

	return cmd
}
