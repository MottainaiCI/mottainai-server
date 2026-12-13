/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package launcher contains the commands of the launchers.
package launcher

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	ui "github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
	yaml "sigs.k8s.io/yaml"
)

func newClient(config *setting.Config) client.HttpClient {
	c, err := utils.CreateClient(config)
	fail(err)
	return c
}

func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err.Error())
		os.Exit(1)
	}
}

func output(cmd *cobra.Command, v interface{}) bool {
	o, _ := cmd.Flags().GetString("output")
	switch o {
	case "json":
		data, _ := json.MarshalIndent(v, "", "  ")
		fmt.Println(string(data))
	case "yaml":
		data, _ := json.Marshal(v)
		y, err := yaml.JSONToYAML(data)
		fail(err)
		fmt.Print(string(y))
	default:
		return false
	}
	return true
}

// readSpec reads a YAML/JSON specification.
func readSpec(file string) map[string]interface{} {
	ans := map[string]interface{}{}
	if file == "" {
		return ans
	}
	data, err := os.ReadFile(file)
	fail(err)
	j, err := yaml.YAMLToJSON(data)
	fail(err)
	fail(json.Unmarshal(j, &ans))
	return ans
}

// parseEntries parses the grants subject:id:perm.
func parseEntries(grants []string) []map[string]string {
	ans := []map[string]string{}
	for _, g := range grants {
		parts := strings.SplitN(g, ":", 3)
		if len(parts) != 3 {
			fail(fmt.Errorf("invalid grant %s (subject:id:perm, e.g. project:web:write)", g))
		}
		ans = append(ans, map[string]string{"subject": parts[0], "id": parts[1], "perm": parts[2]})
	}
	return ans
}

// specFromFlags builds the specification from the file and the flags.
func specFromFlags(cmd *cobra.Command, file string) map[string]interface{} {
	spec := readSpec(file)
	f := cmd.Flags()
	if v, _ := f.GetString("project"); v != "" {
		spec["project"] = v
	}
	if v, _ := f.GetString("task"); v != "" {
		spec["type"], spec["task"] = "task", readSpec(v)
	}
	if v, _ := f.GetString("pipeline"); v != "" {
		spec["type"], spec["pipeline"] = "pipeline", readSpec(v)
	}
	if f.Changed("description") {
		spec["description"], _ = f.GetString("description")
	}
	if v, _ := f.GetString("visibility"); v != "" {
		spec["visibility"] = v
	}
	if f.Changed("grant") {
		g, _ := f.GetStringArray("grant")
		spec["entries"] = parseEntries(g)
	}
	return spec
}

func addSpecFlags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.String("project", "", "Project of the organization")
	f.String("task", "", "File (YAML/JSON) with the definition of the task (type task)")
	f.String("pipeline", "", "File (YAML/JSON) with the definition of the pipeline (type pipeline)")
	f.String("description", "", "Description")
	f.String("visibility", "", "private (only the grants) or internal (the members of the organization see it)")
	f.StringArray("grant", nil, "Access subject:id:perm (user|org|project, read|write|admin; write runs it), repeatable")
}

// NewLauncherCommand returns the command "launcher".
func NewLauncherCommand(config *setting.Config) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "launcher [command] [OPTIONS]",
		Aliases: []string{"launchers", "ln"},
		Short:   "Manage and run the launchers of an organization",
		Long: `A launcher is the definition of a task or of a pipeline (type) of a
project, stored in the inventory of the organization with a name (any
string, max 512 characters; the key is organization and name). It's
never started automatically: the authorized users start it with run and
the task/pipeline runs with the identity of the user that defined the
launcher (owner), so it gets the permissions of the owner.

Access: visibility private (only the grants) or internal (the members of
the organization see it) and grants user/org/project with permission
read (show), write (run) or admin (manage). The owner, the managers of the
organization and the admins of the project are admin. The definition is
visible only to the admins.

  $ mottainai-cli launcher create acme "Deploy prod" --project web --task deploy.yaml \
      --visibility internal --grant project:web:write
  $ mottainai-cli launcher create acme "Nightly build" --project web --pipeline nightly.yaml
  $ mottainai-cli launcher run acme "Deploy prod"
  $ mottainai-cli launcher runs acme "Deploy prod"
`,
	}

	list := &cobra.Command{
		Use: "list <org>", Aliases: []string{"ls"}, Short: "List the launchers visible by the user", Args: cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			l, err := client.LauncherList(newClient(config), args[0])
			fail(err)
			if output(cmd, l) {
				return
			}
			t := ui.NewTable("Name", "Type", "Project", "Owner", "Permission", "Last run", "Status")
			t.ColorStatus = false
			for _, v := range l {
				last := ""
				if v.LastRun != nil {
					last = ui.Age(v.LastRun.Time) + " by " + v.LastRun.ByName
				}
				status := "enabled"
				if v.Disabled {
					status = "disabled"
				}
				t.Append(v.Name, v.Type, v.Project, v.Owner, v.Permission, last, status)
			}
			t.Render()
		},
	}

	show := &cobra.Command{
		Use: "show <org> <name>", Short: "Show a launcher", Args: cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			v, err := client.LauncherShow(newClient(config), args[0], args[1])
			fail(err)
			if !output(cmd, v) {
				data, _ := json.Marshal(v)
				y, _ := yaml.JSONToYAML(data)
				fmt.Print(string(y))
			}
		},
	}

	var file string
	create := &cobra.Command{
		Use: "create <org> <name> --project <project> (--task <file> | --pipeline <file>)", Short: "Define a launcher (you become its owner)",
		Args: cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			spec := specFromFlags(cmd, file)
			spec["name"] = args[1]
			v, err := client.LauncherCreate(newClient(config), args[0], spec)
			fail(err)
			fmt.Printf("Launcher %q created: %s of the project %s, owner %s.\n", v.Name, v.Type, v.Project, v.Owner)
		},
	}
	create.Flags().StringVarP(&file, "file", "f", "", "Specification (YAML or JSON)")
	addSpecFlags(create)

	var updFile string
	var newOwner string
	update := &cobra.Command{
		Use: "update <org> <name>", Short: "Update a launcher", Args: cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			spec := specFromFlags(cmd, updFile)
			if on, _ := cmd.Flags().GetBool("disable"); on {
				spec["disabled"] = true
			}
			if on, _ := cmd.Flags().GetBool("enable"); on {
				spec["disabled"] = false
			}
			if newOwner != "" {
				spec["owner"] = newOwner
			}
			v, err := client.LauncherUpdate(newClient(config), args[0], args[1], spec)
			fail(err)
			fmt.Printf("Launcher %q updated (owner %s).\n", v.Name, v.Owner)
		},
	}
	update.Flags().StringVarP(&updFile, "file", "f", "", "Specification (YAML or JSON)")
	update.Flags().StringVar(&newOwner, "owner", "", "Transfer the launcher to another member (user name or id): only the owner can do it")
	update.Flags().Bool("disable", false, "Disable the launcher")
	update.Flags().Bool("enable", false, "Enable the launcher")
	addSpecFlags(update)

	del := &cobra.Command{
		Use: "delete <org> <name>", Aliases: []string{"rm"}, Short: "Remove a launcher and its runs", Args: cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			fail(client.LauncherDelete(newClient(config), args[0], args[1]))
			fmt.Println("Launcher removed.")
		},
	}

	run := &cobra.Command{
		Use: "run <org> <name>", Short: "Run a launcher", Args: cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			r, err := client.LauncherRunNow(newClient(config), args[0], args[1])
			fail(err)
			if output(cmd, r) {
				return
			}
			if r.TaskID != "" {
				fmt.Printf("Run %s: task %s started.\n", r.ID, r.TaskID)
			} else {
				fmt.Printf("Run %s: pipeline %s started.\n", r.ID, r.PipelineID)
			}
		},
	}

	var limit int
	runs := &cobra.Command{
		Use: "runs <org> <name>", Short: "Runs of a launcher, newest first", Args: cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			l, err := client.LauncherRuns(newClient(config), args[0], args[1], limit)
			fail(err)
			if output(cmd, l) {
				return
			}
			t := ui.NewTable("Run", "When", "By", "Type", "Task/Pipeline", "Error")
			t.ColorStatus = false
			for _, r := range l {
				created := r.TaskID
				if r.PipelineID != "" {
					created = r.PipelineID
				}
				t.Append(r.ID, ui.Age(r.Time), r.ByName, r.Type, created, r.Error)
			}
			t.Render()
		},
	}
	runs.Flags().IntVar(&limit, "limit", 20, "Max runs")

	for _, c := range []*cobra.Command{list, show, run, runs} {
		c.Flags().StringP("output", "o", "", "Output format: json, yaml")
	}
	cmd.AddCommand(list, show, create, update, del, run, runs)
	return cmd
}
