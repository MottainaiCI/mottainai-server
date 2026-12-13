/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package queue

import (
	"encoding/json"
	"fmt"
	"log"
	"os"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	cobra "github.com/spf13/cobra"
)

func newQueueListCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "list [OPTIONS]",
		Short: "List queues",
		Args:  cobra.OnlyValidArgs,
		Run: func(cmd *cobra.Command, args []string) {
			var n []queues.Queue
			var queues_table [][]string

			jsonOutput, _ := cmd.Flags().GetBool("json")

			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}
			req := &schema.Request{
				Route:  v1.Schema.GetQueueRoute("show_all"),
				Target: &n,
			}
			err = fetcher.Handle(req)
			if err != nil {
				log.Fatalln("error:", err)
			}

			if jsonOutput {

				data, _ := json.Marshal(n)
				fmt.Println(string(data))
			} else {

				for _, i := range n {
					queues_table = append(queues_table,
						[]string{
							i.Qid, i.Name,
							fmt.Sprintf("%d", len(i.Waiting)),
							fmt.Sprintf("%d", len(i.InProgress)),
							fmt.Sprintf("%d", len(i.PipelinesWaiting)),
							fmt.Sprintf("%d", len(i.PipelinesInProgress)),
							i.CreationDate, i.UpdateDate,
						},
					)
				}

				table := ui.NewTable(
					"Queue Id", "Queue Name",
					"# Waiting Tasks", "# In Progress Tasks",
					"# Waiting Pipelines", "# In Progress Pipelines",
					"Creation Date", "Update Date",
				)

				for _, v := range queues_table {
					table.Append(v...)
				}
				table.Render()
			}
		},
	}

	var flags = cmd.Flags()
	flags.Bool("json", false, "JSON output")

	return cmd
}
