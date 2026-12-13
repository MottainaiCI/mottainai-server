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
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
)

func newQueueDeleteCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "delete [OPTIONS]",
		Short: "Delete queue (dev only)",
		Args:  cobra.OnlyValidArgs,
		PreRun: func(cmd *cobra.Command, args []string) {
			qid, _ := cmd.Flags().GetString("qid")

			if qid == "" {
				fmt.Println("Missing queue id field")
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

			resp, err := fetcher.QueueDelete(qid)
			if err != nil {
				log.Fatalln("error:", err)
			}

			tools.PrintResponse(resp)
		},
	}

	var flags = cmd.Flags()
	flags.String("qid", "", "Queue ID")

	return cmd
}
