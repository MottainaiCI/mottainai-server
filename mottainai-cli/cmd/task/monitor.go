/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package task

import (
	"fmt"
	"os"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
)

func newTaskMonitorCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "monitor id1 id2 id3 ...",
		Short: "Monitor tasks and propagate exit status",
		Run: func(cmd *cobra.Command, args []string) {
			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			var tasks = make(map[string]bool)
			for _, id := range args {
				tasks[id] = false
			}
			MonitorTasks(fetcher, tasks)
		},
	}

	return cmd
}
