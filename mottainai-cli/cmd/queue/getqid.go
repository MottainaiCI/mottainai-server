/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package queue

import (
	"fmt"
	"log"
	"os"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	cobra "github.com/spf13/cobra"
)

func newQueueGetQidCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "get-qid <queue-name> [OPTIONS]",
		Short: "Retrieve Queue Id by queue name (dev only)",
		Args:  cobra.OnlyValidArgs,
		PreRun: func(cmd *cobra.Command, args []string) {
			if len(args) == 0 {
				fmt.Println("Missing queue name")
				os.Exit(1)
			}
		},
		Run: func(cmd *cobra.Command, args []string) {
			var qid string

			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			req := &schema.Request{
				Route: v1.Schema.GetQueueRoute("get_qid"),
				Options: map[string]interface{}{
					":name": args[0],
				},
				Target: &qid,
			}
			err = fetcher.Handle(req)
			if err != nil {
				if req.Response != nil {
					fmt.Println("ERROR: ", req.Response.StatusCode)
					fmt.Println(string(req.ResponseRaw))
				} else {
					log.Fatalln("error:", err)
				}
				os.Exit(1)
			}

			fmt.Println(qid)
		},
	}

	return cmd
}
