/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package nodequeue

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

func newNodeQueueListCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "list [OPTIONS]",
		Short: "List node queues",
		Args:  cobra.OnlyValidArgs,
		Run: func(cmd *cobra.Command, args []string) {
			var n []queues.NodeQueues
			var node_table [][]string

			jsonOutput, _ := cmd.Flags().GetBool("json")

			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			req := &schema.Request{
				Route:  v1.Schema.GetNodeQueueRoute("show_all"),
				Target: &n,
			}

			err = fetcher.Handle(req)
			if err != nil {

				if req.Response != nil {
					fmt.Println("ERROR: ", req.Response.StatusCode)
					fmt.Println(string(req.ResponseRaw))
				}

				log.Fatalln("error:", err)
			}

			if jsonOutput {
				data, _ := json.Marshal(n)
				fmt.Println(string(data))
			} else {
				for _, i := range n {

					nq := []string{}
					for k, _ := range i.Queues {
						nq = append(nq, k)
					}

					node_table = append(node_table,
						[]string{
							i.ID,
							i.AgentKey,
							i.NodeId,
							fmt.Sprintf("%d", len(nq)),
							i.CreationDate,
						},
					)
				}

				table := ui.NewTable("ID", "Agent Key", "NodeId", "# Queues", "Creation Date")

				for _, v := range node_table {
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
