/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package pipeline

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sort"
	"time"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	citasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
	cobra "github.com/spf13/cobra"
)

func newPipelineListCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "list [OPTIONS]",
		Short: "List pipelines",
		Args:  cobra.OnlyValidArgs,
		Run: func(cmd *cobra.Command, args []string) {
			var err error
			var tlist []citasks.Pipeline
			var task_table [][]string
			var quiet bool

			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			req := &schema.Request{
				Route:  v1.Schema.GetTaskRoute("pipeline_list"),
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

			if req.Response != nil && req.Response.StatusCode != 200 {
				fmt.Println("ERROR: ", req.Response.StatusCode)
				fmt.Println(string(req.ResponseRaw))
				os.Exit(1)
			}

			sort.Slice(tlist[:], func(i, j int) bool {
				return tlist[i].CreatedTime > tlist[j].CreatedTime
			})

			quiet, _ = cmd.Flags().GetBool("quiet")
			jsonOutput, _ := cmd.Flags().GetBool("json")

			if jsonOutput {
				data, err := json.Marshal(tlist)
				if err != nil {
					fmt.Println(fmt.Errorf("Error on convert data to json: %s", err.Error()))
					os.Exit(1)
				}
				fmt.Println(string(data))
			} else {
				if quiet {
					for _, i := range tlist {
						fmt.Println(i.ID)
					}
					return
				}

				for _, i := range tlist {
					t, _ := time.Parse("20060102150405", i.CreatedTime)
					task_table = append(task_table, []string{i.ID, i.Name, t.String()})
				}

				table := ui.NewTable("ID", "Name", "Created")

				for _, v := range task_table {
					table.Append(v...)
				}
				table.Render()
			}

		},
	}

	var flags = cmd.Flags()
	flags.BoolP("quiet", "q", false, "Quiet Output")
	flags.BoolP("json", "j", false, "Json output")

	return cmd
}
