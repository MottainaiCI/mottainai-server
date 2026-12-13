/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package node

import (
	"encoding/json"
	"fmt"
	"log"
	"os"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	cobra "github.com/spf13/cobra"
)

func newNodeListCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "list [OPTIONS]",
		Short: "List nodes",
		Args:  cobra.OnlyValidArgs,
		Run: func(cmd *cobra.Command, args []string) {
			var n []nodes.Node
			var node_table [][]string

			jsonOutput, _ := cmd.Flags().GetBool("json")
			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			req := &schema.Request{
				Route:  v1.Schema.GetNodeRoute("show_all"),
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
					node_table = append(node_table, []string{
						i.ID, i.Hostname, i.OrgID, i.TokenID, i.NodeID,
						i.QueuesSource, i.LastReport,
					})
				}

				table := ui.NewTable("ID", "Hostname", "Organization", "Token", "Node ID", "Queues", "Last Report")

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
