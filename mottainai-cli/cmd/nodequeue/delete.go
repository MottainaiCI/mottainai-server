/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package nodequeue

import (
	"fmt"
	"os"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
)

func newNodeQueueDeleteCommand(config *setting.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:   "delete [OPTIONS]",
		Short: "delete a node queue (dev only)",
		Args:  cobra.OnlyValidArgs,
		PreRun: func(cmd *cobra.Command, args []string) {
			akey, _ := cmd.Flags().GetString("agent-key")
			nid, _ := cmd.Flags().GetString("node-id")

			if akey == "" {
				fmt.Println("Missing agent-key field")
				os.Exit(1)
			}

			if nid == "" {
				fmt.Println("Missing node-id field")
				os.Exit(1)
			}

		},
		Run: func(cmd *cobra.Command, args []string) {
			akey, _ := cmd.Flags().GetString("agent-key")
			nid, _ := cmd.Flags().GetString("node-id")

			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			resp, err := fetcher.NodeQueueDelete(akey, nid)

			if err != nil {
				if resp.Request != nil && resp.Request.Response != nil {
					fmt.Println("ERROR: ", resp.Request.Response.StatusCode)
					fmt.Println(string(resp.Request.ResponseRaw))
					os.Exit(1)
				} else {
					tools.CheckError(err)
				}
			}

			tools.PrintResponse(resp)
		},
	}

	var flags = cmd.Flags()
	flags.String("agent-key", "", "Agent Key of the node")
	flags.String("node-id", "", "NodeID of the node")

	return cmd
}
