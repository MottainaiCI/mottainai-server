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

func newNodeQueueAddTaskCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "add-task [OPTIONS]",
		Short: "Add a task to a node queue (dev only)",
		Args:  cobra.OnlyValidArgs,
		PreRun: func(cmd *cobra.Command, args []string) {
			akey, _ := cmd.Flags().GetString("agent-key")
			nid, _ := cmd.Flags().GetString("node-id")
			tid, _ := cmd.Flags().GetString("tid")
			queue, _ := cmd.Flags().GetString("queue")

			if akey == "" {
				fmt.Println("Missing agent-key field")
				os.Exit(1)
			}

			if nid == "" {
				fmt.Println("Missing node-id field")
				os.Exit(1)
			}

			if queue == "" {
				fmt.Println("Missing queue field")
				os.Exit(1)
			}

			if tid == "" {
				fmt.Println("Missing task id field")
				os.Exit(1)
			}

		},
		Run: func(cmd *cobra.Command, args []string) {
			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			akey, _ := cmd.Flags().GetString("agent-key")
			nid, _ := cmd.Flags().GetString("node-id")
			tid, _ := cmd.Flags().GetString("tid")
			queue, _ := cmd.Flags().GetString("queue")

			resp, err := fetcher.NodeQueueAddTask(akey, nid, queue, tid)

			tools.CheckError(err)
			tools.PrintResponse(resp)
		},
	}

	var flags = cmd.Flags()
	flags.String("agent-key", "", "Agent Key of the node")
	flags.String("node-id", "", "NodeID of the node")
	flags.StringP("queue", "q", "", "Queue name")
	flags.StringP("tid", "t", "", "Task ID")

	return cmd
}
