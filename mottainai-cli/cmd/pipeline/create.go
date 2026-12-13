/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package pipeline

import (
	"encoding/json"
	"fmt"
	"io/ioutil"
	"os"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	task "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	cobra "github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

func newPipelineCreateCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "create [OPTIONS]",
		Short: "Create a new pipeline",
		Args:  cobra.OnlyValidArgs,
		// TODO: PreRun check of minimal args if --json is not present
		Run: func(cmd *cobra.Command, args []string) {
			var err error
			var jsonfile string
			var p = &task.Pipeline{}
			dat := make(map[string]interface{})

			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}

			jsonfile, _ = cmd.Flags().GetString("json")
			yamlfile, _ := cmd.Flags().GetString("yaml")

			if jsonfile != "" {
				content, err := ioutil.ReadFile(jsonfile)
				tools.CheckError(err)

				if err := json.Unmarshal(content, &dat); err != nil {
					panic(err)
				}
			} else if yamlfile != "" {
				content, err := ioutil.ReadFile(yamlfile)
				if err != nil {
					panic(err)
				}
				if err := yaml.Unmarshal(content, &p); err != nil {
					panic(err)
				}
				dat = p.ToMap(false)
			}

			if cmd.Flag("project").Changed {
				project, _ := cmd.Flags().GetString("project")
				dat["project_id"] = project
			}

			res, err := fetcher.PipelineCreate(dat)
			tools.CheckError(err)

			tid := res.ID
			if tid == "" {
				tools.PrintResponse(res)
				panic("Failed creating task")
			}

			fmt.Println("-------------------------")
			fmt.Println("Pipeline " + tid + " has been created")
			fmt.Println("-------------------------")
			fmt.Println("Information: ", tools.BuildCmdArgs(cmd, "pipeline show "+tid))
			fmt.Println("-------------------------")
		},
	}

	var flags = cmd.Flags()
	flags.String("json", "",
		"Decode parameters from a JSON file ( e.g. /path/to/file.json )")
	flags.String("yaml", "",
		"Decode parameters from a YAML file ( e.g. /path/to/file.yaml )")
	flags.String("project", "",
		"Create the pipeline inside the project <org>/<project> (you need write access to the project)")

	return cmd
}
