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

func newQueueDelPipelineInProgressCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "del-pipeline-in-progress [OPTIONS]",
		Short: "Del pipeline in progress to a queue (dev only)",
		Args:  cobra.OnlyValidArgs,
		PreRun: func(cmd *cobra.Command, args []string) {
			qid, _ := cmd.Flags().GetString("qid")
			pid, _ := cmd.Flags().GetString("pipelineid")

			if qid == "" {
				fmt.Println("Missing queue id field")
				os.Exit(1)
			}
			if pid == "" {
				fmt.Println("Missing pipeline id field")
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
			pid, _ := cmd.Flags().GetString("pipelineid")

			req := &schema.Request{
				Route: v1.Schema.GetQueueRoute("del_pipeline_in_progress"),
				Options: map[string]interface{}{
					":qid": qid,
					":pid": pid,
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
	flags.StringP("pipelineid", "t", "", "Pipeline ID")

	return cmd
}
