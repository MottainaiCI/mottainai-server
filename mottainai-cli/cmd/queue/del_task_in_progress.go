/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package queue

import (
	"fmt"
	"log"
	"os"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
)

func newQueueDelTaskInProgressCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "del-task-in-progress [OPTIONS]",
		Short: "Remove task in progress from a queue (dev only)",
		Args:  cobra.OnlyValidArgs,
		PreRun: func(cmd *cobra.Command, args []string) {
			qid, _ := cmd.Flags().GetString("qid")
			tid, _ := cmd.Flags().GetString("taskid")

			if qid == "" {
				fmt.Println("Missing queue id field")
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

			qid, _ := cmd.Flags().GetString("qid")
			tid, _ := cmd.Flags().GetString("taskid")

			req := &schema.Request{
				Route: v1.Schema.GetQueueRoute("del_task_in_progress"),
				Options: map[string]interface{}{
					":qid": qid,
					":tid": tid,
				},
			}

			resp, err := fetcher.HandleAPIResponse(req)
			if err != nil {

				if req.Response != nil {
					fmt.Println("ERROR: ", req.Response.StatusCode)
					fmt.Println(string(req.ResponseRaw))
					os.Exit(1)
				}

				log.Fatalln("error:", err)
			}
			tools.PrintResponse(resp)
		},
	}

	var flags = cmd.Flags()
	flags.String("qid", "", "Queue ID")
	flags.StringP("taskid", "t", "", "Task ID")

	return cmd
}
