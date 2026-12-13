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

	cobra "github.com/spf13/cobra"
)

func newTaskDownloadCommand(config *setting.Config) *cobra.Command {
	var filters []string

	var cmd = &cobra.Command{
		Use:   "download <taskid> <target> [OPTIONS]",
		Short: "Download task artefacts",
		Args:  cobra.RangeArgs(2, 2),
		Run: func(cmd *cobra.Command, args []string) {
			id := args[0]
			target := args[1]
			if len(id) == 0 || len(target) == 0 {
				log.Fatalln("You need to define a task id and a target")
			}
			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			tr := utils.StartTransfers(fetcher, "download")
			err = fetcher.DownloadArtefactsFromTask(id, target, filters)
			tr.Close()
			if err != nil {
				log.Fatalln(err)
			}
		},
	}

	cmd.Flags().StringArrayVarP(&filters, "filter", "f", []string{},
		"Define regex rule for filter artefacts to download.")
	return cmd
}
