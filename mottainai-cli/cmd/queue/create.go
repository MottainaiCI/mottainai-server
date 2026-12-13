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

func newQueueCreateCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "create [OPTIONS]",
		Short: "Create queue (dev only)",
		Args:  cobra.OnlyValidArgs,
		PreRun: func(cmd *cobra.Command, args []string) {
			queue, _ := cmd.Flags().GetString("queue")

			if queue == "" {
				fmt.Println("Missing queue field")
				os.Exit(1)
			}
			if org, _ := cmd.Flags().GetString("org"); org == "" {
				fmt.Println("Missing org field")
				os.Exit(1)
			}
		},
		Run: func(cmd *cobra.Command, args []string) {
			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			queue, _ := cmd.Flags().GetString("queue")

			org, _ := cmd.Flags().GetString("org")
			resp, err := fetcher.QueueCreate(org, queue)
			if err != nil {
				log.Fatalln("error:", err)
			}

			tools.PrintResponse(resp)
		},
	}

	var flags = cmd.Flags()
	flags.String("queue", "", "Name of the queue to create")
	flags.String("org", "", "Id of the organization of the queue")

	return cmd
}
