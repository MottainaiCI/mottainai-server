/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package task

import (
	"fmt"
	"log"
	"os"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
)

func newTaskArtefactsCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "artefacts <taskid> [OPTIONS]",
		Short: "Show artefacts of a task",
		Args:  cobra.RangeArgs(1, 1),
		Run: func(cmd *cobra.Command, args []string) {
			var tlist []string

			id := args[0]
			if len(id) == 0 {
				log.Fatalln("You need to define a task id")
			}

			fmt.Println("Artefacts for:", id)
			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}
			req := &schema.Request{
				Route: v1.Schema.GetTaskRoute("artefact_list"),
				Options: map[string]interface{}{
					":id": id,
				},
				Target: &tlist,
			}
			err = fetcher.Handle(req)
			tools.CheckError(err)

			for _, i := range tlist {
				fmt.Println("- " + i)
			}
		},
	}

	return cmd
}
