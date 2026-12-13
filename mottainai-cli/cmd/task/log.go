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
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
)

func newTaskLogCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "log <taskid> [OPTIONS]",
		Short: "Show log of a task",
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

			buff, err := fetcher.TaskLog(id)
			if err != nil {
				panic(err)
			}
			tools.PrintBuff(buff)
		},
	}

	return cmd
}
