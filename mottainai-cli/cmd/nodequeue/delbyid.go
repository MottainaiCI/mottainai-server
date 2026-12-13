/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package nodequeue

import (
	"fmt"
	"log"
	"os"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
)

func newNodeQueueDeleteByIdCommand(config *setting.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:   "delete_byid <id> [OPTIONS]",
		Short: "delete a node queue by id (dev only)",
		Args:  cobra.RangeArgs(1, 1),
		Run: func(cmd *cobra.Command, args []string) {
			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			id := args[0]
			if len(id) == 0 {
				log.Fatalln("You need to defina a node id")
			}
			resp, err := fetcher.NodeQueueDelById(id)

			if err != nil {
				if resp.Request != nil && resp.Request.Response != nil {
					fmt.Println("ERROR: ", resp.Request.Response.StatusCode)
					fmt.Println(string(resp.Request.ResponseRaw))
					os.Exit(1)
				} else {
					tools.CheckError(err)
				}
			}

			tools.PrintResponse(resp)
		},
	}

	return cmd
}
