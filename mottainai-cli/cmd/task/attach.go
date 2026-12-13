/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package task

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"strconv"
	"time"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	citasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	cobra "github.com/spf13/cobra"
)

func newTaskAttachCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "attach <taskid> [OPTIONS]",
		Short: "attach to a task output",
		Args:  cobra.RangeArgs(1, 1),
		Run: func(cmd *cobra.Command, args []string) {
			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			id := args[0]
			if len(id) == 0 {
				log.Fatalln("You need to define a task id")
			}
			var pos = 0

			for {
				time.Sleep(time.Second + 2)
				var t citasks.Task

				var err error
				req := &schema.Request{
					Route: v1.Schema.GetTaskRoute("as_json"),
					Options: map[string]interface{}{
						":id": id,
					},
				}
				err = fetcher.HandleRaw(req, func(b io.ReadCloser) error {
					return json.NewDecoder(b).Decode(&t)
				})
				tools.CheckError(err)

				if t.Status != "running" {
					if t.Status == "done" && pos == 0 {
						buff, err := fetcher.TaskLog(id)
						tools.CheckError(err)
						tools.PrintBuff(buff)
					} else {
						if t.Status == "none" || t.Status == "waiting" {
							// Sleeping...
							fmt.Println("Task not running... sleeping.")
							continue
						} else {
							fmt.Println("Build status: " + t.Status + " Can't attach to any live stream.")
						}
					}
					return
				}

				buff, err := fetcher.TaskStream(id, strconv.Itoa(pos))
				tools.CheckError(err)
				pos += len(buff)
				tools.PrintBuff(buff)
			}

		},
	}

	return cmd
}
