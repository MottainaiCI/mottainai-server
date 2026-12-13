/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package task

import (
	"fmt"
	"log"
	"os"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	citasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	cobra "github.com/spf13/cobra"
)

func newTaskInspectCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "inspect <taskid> [OPTIONS]",
		Short: "Inspect a task for debugging",
		Args:  cobra.RangeArgs(1, 1),
		Run: func(cmd *cobra.Command, args []string) {
			id := args[0]
			if len(id) == 0 {
				log.Fatalln("You need to define a task id")
			}

			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			task_info, err := citasks.FetchTask(fetcher, id)
			if err != nil {
				fmt.Println("Error: " + err.Error())
			}
			fmt.Println(task_info)
		},
	}

	return cmd
}
