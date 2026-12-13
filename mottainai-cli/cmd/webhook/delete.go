/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package webhook

import (
	"fmt"
	"log"
	"os"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	event "github.com/MottainaiCI/mottainai-server/pkg/event"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
)

func newWebHookDeleteCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "delete <webhook> [task|pipeline]",
		Short: "Delete a task or a pipeline associated to a webhook",
		Args:  cobra.RangeArgs(2, 2),
		Run: func(cmd *cobra.Command, args []string) {
			var err error
			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			id := args[0]
			if len(id) == 0 {
				log.Fatalln("You need to define a webhook id")
			}
			mytype := args[1]
			if mytype != "task" && mytype != "pipeline" {
				log.Fatalln("You can delete a task or a pipeline associated to a webhook")
			}
			var res event.APIResponse
			switch mytype {
			case "task":
				res, err = fetcher.WebHookDeleteTask(id)
			case "pipeline":
				res, err = fetcher.WebHookDeletePipeline(id)

			}
			tools.CheckError(err)
			tools.PrintResponse(res)
		},
	}

	return cmd
}
