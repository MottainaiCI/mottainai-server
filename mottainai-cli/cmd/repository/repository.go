/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package repository contains the commands of the repositories of the
// projects (git repository + workflows + IaC).
package repository

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	ui "github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	repository "github.com/MottainaiCI/mottainai-server/pkg/repository"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
	yaml "sigs.k8s.io/yaml"
)

// view is a repository returned by the API (orgmanager.RepositoryView,
// not imported to keep the CLI out of the server packages).
type view struct {
	repository.Repository
	Organization string `json:"organization"`
	Project      string `json:"project"`
	Permission   string `json:"permission"`
}

type page[T any] struct {
	Items    []T `json:"items"`
	Total    int `json:"total"`
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
}

// runResult is the result of a run of a workflow.
type runResult struct {
	Repository string `json:"repository"`
	Workflow   string `json:"workflow"`
	Kind       string `json:"kind"`
	Tool       string `json:"tool"`
	Action     string `json:"action"`
	TaskID     string `json:"task_id,omitempty"`
	PipelineID string `json:"pipeline_id,omitempty"`
}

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

func toYAML(v interface{}) string {
	data, _ := json.Marshal(v)
	y, err := yaml.JSONToYAML(data)
	fail(err)
	return string(y)
}

// output prints v in the format of --output (json, yaml): false when the
// default (table) output is requested.
func output(cmd *cobra.Command, v interface{}) bool {
	o, _ := cmd.Flags().GetString("output")
	switch o {
	case "json":
		data, _ := json.MarshalIndent(v, "", "  ")
		fmt.Println(string(data))
	case "yaml":
		fmt.Print(toYAML(v))
	case "":
		return false
	default:
		fail(fmt.Errorf("invalid output %s: use json or yaml", o))
	}
	return true
}

// readSpec reads a YAML/JSON specification (RepositorySpec fields).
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

// parsePairs parses the K=V values.
func parsePairs(values []string, what string) map[string]string {
	ans := map[string]string{}
	for _, v := range values {
		k, val, ok := strings.Cut(v, "=")
		if !ok || k == "" {
			fail(fmt.Errorf("invalid %s %q: use KEY=VALUE", what, v))
		}
		ans[k] = val
	}
	return ans
}

// specFromFlags builds the specification from the file and the flags
// (the flags override the file).
func specFromFlags(cmd *cobra.Command) map[string]interface{} {
	f := cmd.Flags()
	file, _ := f.GetString("file")
	spec := readSpec(file)
	for _, n := range []string{"url", "branch", "secret", "description", "integration"} {
		if f.Changed(n) {
			spec[n], _ = f.GetString(n)
		}
	}
	if f.Changed("property") {
		props, _ := f.GetStringArray("property")
		merged := map[string]interface{}{}
		if old, ok := spec["properties"].(map[string]interface{}); ok {
			merged = old
		}
		for k, v := range parsePairs(props, "property") {
			merged[k] = v
		}
		spec["properties"] = merged
	}
	return spec
}

func addSpecFlags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.StringP("file", "f", "", "Specification (YAML or JSON): name, description, url, branch, secret, integration, properties, workflows, iac")
	f.String("url", "", "URL of the git repository")
	f.String("branch", "", "Branch (default of the server: the default branch)")
	f.String("secret", "", "Secret with the private key used to clone the repository (empty removes it)")
	f.String("description", "", "Description")
	f.String("integration", "", "Integration (SCM provider) of the repository")
	f.StringArray("property", nil, "Property KEY=VALUE, repeatable")
}

func addPageFlags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.Int("page", 1, "Page (from 1)")
	f.Int("page-size", 0, "Items per page (default of the server)")
}

func pageOpts(cmd *cobra.Command, filters ...string) client.PageOpts {
	f := cmd.Flags()
	p := client.PageOpts{Filters: map[string]string{}}
	p.Page, _ = f.GetInt("page")
	p.PageSize, _ = f.GetInt("page-size")
	if f.Lookup("search") != nil {
		p.Search, _ = f.GetString("search")
	}
	for _, n := range filters {
		p.Filters[strings.ReplaceAll(n, "-", "_")], _ = f.GetString(n)
	}
	return p
}

func footer(page, shown, total int) {
	if shown < total {
		fmt.Printf("Page %d: %d of %d (--page, --page-size).\n", page, shown, total)
	}
}

func sortedKeys[T any](m map[string]T) []string {
	ans := make([]string, 0, len(m))
	for k := range m {
		ans = append(ans, k)
	}
	sort.Strings(ans)
	return ans
}

func printRepository(r *view) {
	fmt.Printf("Repository:  %s\nID:          %s\nProject:     %s/%s\n", r.Name, r.ID, r.Organization, r.Project)
	if r.Description != "" {
		fmt.Printf("Description: %s\n", r.Description)
	}
	fmt.Printf("URL:         %s\nBranch:      %s\n", r.URL, r.Branch)
	if r.Secret != "" {
		fmt.Printf("Secret:      %s\n", r.Secret)
	}
	if r.Integration != "" {
		fmt.Printf("Integration: %s\n", r.Integration)
	}
	fmt.Printf("Permission:  %s\n", r.Permission)
	for _, k := range sortedKeys(r.Properties) {
		fmt.Printf("Property:    %s=%s\n", k, r.Properties[k])
	}

	t := ui.NewTable("Workflow", "Kind", "Tool", "Directory", "Image/Remote", "Queue", "State", "Updated")
	add := func(kind string, wfs map[string]repository.Workflow) {
		for _, n := range sortedKeys(wfs) {
			w := wfs[n]
			where := w.Image
			if w.Remote != "" {
				where = "remote:" + w.Remote
			}
			state, updated := "", ""
			if s, ok := r.State[n]; ok && s != nil {
				state = strings.TrimSpace(s.Action + " " + s.Status)
				updated = s.UpdatedTime
			}
			t.Append(n, kind, w.Tool, w.Directory, where, w.Queue, state, updated)
		}
	}
	add("workflow", r.Workflows)
	add("iac", r.IaC)
	if t.Len() > 0 {
		t.Render()
	}
}

// NewRepositoryCommand returns the command "repository".
func NewRepositoryCommand(config *setting.Config) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "repository [command] [OPTIONS]",
		Aliases: []string{"repo", "repositories"},
		Short:   "Manage the repositories (workflows and IaC) of a project",
		Long: `A repository is a resource of a project: git URL, branch, secret (the
private key to clone it), properties and the workflows (tools task,
pipeline, gitlab, argo) and the IaC (tools opentofu, lxd-compose,
ssh-compose) executed from it. A run creates the task (or the pipeline)
of the tool with your identity; the executors record the state, the
events and the reports of the workflow.

  $ mottainai-cli repository create acme web infra -f infra.yaml
  $ mottainai-cli repository create acme web app --url https://git.example.com/app.git --branch main
  $ mottainai-cli repository run acme web infra --workflow prod --action plan
  $ mottainai-cli repository state acme web infra
  $ mottainai-cli repository events acme web infra --workflow prod
  $ mottainai-cli repository reports acme web infra
  $ mottainai-cli repository report acme web infra <report-id>

Example of specification (infra.yaml):

  description: Infrastructure
  url: https://git.example.com/infra.git
  branch: main
  secret: deploy-key
  properties:
    env: prod
  iac:
    prod:
      tool: opentofu
      directory: envs/prod
      image: ghcr.io/opentofu/opentofu:latest
      queue: iac
      secrets: [{name: aws-key, env: AWS_ACCESS_KEY_ID}]
`,
	}

	list := &cobra.Command{
		Use: "list <org> <project>", Aliases: []string{"ls"}, Short: "List the repositories of the project",
		Args: cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			var p page[view]
			fail(client.RepositoryList(newClient(config), args[0], args[1], pageOpts(cmd), &p))
			if output(cmd, p) {
				return
			}
			t := ui.NewTable("Name", "URL", "Branch", "Workflows", "IaC", "Permission")
			t.ColorStatus = false
			for _, r := range p.Items {
				t.Append(r.Name, r.URL, r.Branch, strings.Join(sortedKeys(r.Workflows), ","),
					strings.Join(sortedKeys(r.IaC), ","), r.Permission)
			}
			t.Render()
			footer(p.Page, len(p.Items), p.Total)
		},
	}
	addPageFlags(list)
	list.Flags().String("search", "", "Substring of the name")

	show := &cobra.Command{
		Use: "show <org> <project> <name>", Short: "Show a repository with its workflows", Args: cobra.ExactArgs(3),
		Run: func(cmd *cobra.Command, args []string) {
			var r view
			fail(client.RepositoryShow(newClient(config), args[0], args[1], args[2], &r))
			if !output(cmd, r) {
				printRepository(&r)
			}
		},
	}

	create := &cobra.Command{
		Use: "create <org> <project> <name> (-f <file> | --url <url>)", Short: "Add a repository to the project (project admins)",
		Args: cobra.ExactArgs(3),
		Run: func(cmd *cobra.Command, args []string) {
			spec := specFromFlags(cmd)
			spec["name"] = args[2]
			var r view
			fail(client.RepositoryCreate(newClient(config), args[0], args[1], spec, &r))
			if !output(cmd, r) {
				fmt.Printf("Repository %s created (id %s).\n", r.Name, r.ID)
			}
		},
	}
	addSpecFlags(create)

	update := &cobra.Command{
		Use: "update <org> <project> <name> [-f <file>] [flags]", Short: "Update a repository (the missing fields aren't changed)",
		Args: cobra.ExactArgs(3),
		Run: func(cmd *cobra.Command, args []string) {
			spec := specFromFlags(cmd)
			spec["name"] = args[2]
			var r view
			fail(client.RepositoryUpdate(newClient(config), args[0], args[1], args[2], spec, &r))
			if !output(cmd, r) {
				fmt.Printf("Repository %s updated.\n", r.Name)
			}
		},
	}
	addSpecFlags(update)

	del := &cobra.Command{
		Use: "delete <org> <project> <name>", Aliases: []string{"rm"}, Short: "Remove a repository with its events and reports",
		Args: cobra.ExactArgs(3),
		Run: func(cmd *cobra.Command, args []string) {
			fail(client.RepositoryDelete(newClient(config), args[0], args[1], args[2]))
			fmt.Printf("Repository %s removed.\n", args[2])
		},
	}

	run := &cobra.Command{
		Use:   "run <org> <project> <name> --workflow <workflow> [--action <action>] [--commit <sha>] [--env K=V]...",
		Short: "Run a workflow (or an IaC action) of the repository",
		Long: `Run a workflow of the repository: the task (or the pipeline) of the tool
is created with your identity (write permission on the project).

Actions of the tools (default: the first one):
  opentofu: plan, apply, destroy, output
  lxd-compose: apply, deploy, destroy, validate
  ssh-compose: apply, validate
  gitlab: pipeline
  argo: submit, event

  $ mottainai-cli repository run acme web infra --workflow prod --action apply
  $ mottainai-cli repository run acme web app --workflow ci --commit 1a2b3c --env DEBUG=1
`,
		Args: cobra.ExactArgs(3),
		Run: func(cmd *cobra.Command, args []string) {
			f := cmd.Flags()
			spec := map[string]interface{}{}
			spec["workflow"], _ = f.GetString("workflow")
			if spec["workflow"] == "" {
				fail(fmt.Errorf("--workflow is required"))
			}
			spec["action"], _ = f.GetString("action")
			spec["commit"], _ = f.GetString("commit")
			env, _ := f.GetStringArray("env")
			parsePairs(env, "environment variable")
			spec["environment"] = env
			var r runResult
			fail(client.RepositoryRun(newClient(config), args[0], args[1], args[2], spec, &r))
			if output(cmd, r) {
				return
			}
			if r.PipelineID != "" {
				fmt.Printf("Workflow %s (%s %s): pipeline %s started.\n", r.Workflow, r.Tool, r.Action, r.PipelineID)
			} else {
				fmt.Printf("Workflow %s (%s %s): task %s started.\n", r.Workflow, r.Tool, r.Action, r.TaskID)
			}
		},
	}
	run.Flags().String("workflow", "", "Workflow (or IaC) to run")
	run.Flags().String("action", "", "Action of the tool (default: the first action of the tool)")
	run.Flags().String("commit", "", "Commit to check out (default: the head of the branch)")
	run.Flags().StringArray("env", nil, "Additional environment variable KEY=VALUE, repeatable")

	state := &cobra.Command{
		Use: "state <org> <project> <name>", Short: "State of the workflows of the repository", Args: cobra.ExactArgs(3),
		Run: func(cmd *cobra.Command, args []string) {
			var l []repository.State
			fail(client.RepositoryState(newClient(config), args[0], args[1], args[2], &l))
			if output(cmd, l) {
				return
			}
			t := ui.NewTable("Workflow", "Kind", "Tool", "Action", "Status", "Task", "Commit", "Resources", "Summary", "Updated")
			for _, s := range l {
				summary := []string{}
				for _, k := range sortedKeys(s.Summary) {
					summary = append(summary, k+"="+strconv.Itoa(s.Summary[k]))
				}
				t.Append(s.Workflow, s.Kind, s.Tool, s.Action, s.Status, s.TaskID, s.Commit,
					strconv.Itoa(len(s.Resources)), strings.Join(summary, " "), s.UpdatedTime)
			}
			t.Render()
		},
	}

	events := &cobra.Command{
		Use: "events <org> <project> <name> [--workflow W] [--task-id T] [--type T]", Short: "Events of the workflows, newest first",
		Args: cobra.ExactArgs(3),
		Run: func(cmd *cobra.Command, args []string) {
			var p page[repository.Event]
			fail(client.RepositoryEvents(newClient(config), args[0], args[1], args[2],
				pageOpts(cmd, "workflow", "task-id", "type"), &p))
			if output(cmd, p) {
				return
			}
			t := ui.NewTable("Time", "Workflow", "Tool", "Action", "Type", "Task", "By", "Message")
			t.ColorStatus = false
			for _, e := range p.Items {
				t.Append(e.Time, e.Workflow, e.Tool, e.Action, e.Type, e.TaskID, e.By, e.Message)
			}
			t.Render()
			footer(p.Page, len(p.Items), p.Total)
		},
	}
	addPageFlags(events)
	events.Flags().String("workflow", "", "Only the events of the workflow")
	events.Flags().String("task-id", "", "Only the events of the task")
	events.Flags().String("type", "", "Only the events of the type")

	reports := &cobra.Command{
		Use: "reports <org> <project> <name> [--workflow W] [--task-id T]", Short: "Reports of the workflows (without content), newest first",
		Args: cobra.ExactArgs(3),
		Run: func(cmd *cobra.Command, args []string) {
			var p page[repository.Report]
			fail(client.RepositoryReports(newClient(config), args[0], args[1], args[2],
				pageOpts(cmd, "workflow", "task-id"), &p))
			if output(cmd, p) {
				return
			}
			t := ui.NewTable("ID", "Time", "Workflow", "Tool", "Action", "Task", "Format", "Summary")
			t.ColorStatus = false
			for _, r := range p.Items {
				summary := []string{}
				for _, k := range sortedKeys(r.Summary) {
					summary = append(summary, k+"="+strconv.Itoa(r.Summary[k]))
				}
				t.Append(r.ID, r.Time, r.Workflow, r.Tool, r.Action, r.TaskID, r.Format, strings.Join(summary, " "))
			}
			t.Render()
			footer(p.Page, len(p.Items), p.Total)
		},
	}
	addPageFlags(reports)
	reports.Flags().String("workflow", "", "Only the reports of the workflow")
	reports.Flags().String("task-id", "", "Only the reports of the task")

	report := &cobra.Command{
		Use: "report <org> <project> <name> <report-id>", Short: "Print the content of a report", Args: cobra.ExactArgs(4),
		Run: func(cmd *cobra.Command, args []string) {
			var r repository.Report
			fail(client.RepositoryReport(newClient(config), args[0], args[1], args[2], args[3], &r))
			if output(cmd, r) {
				return
			}
			fmt.Fprintf(os.Stderr, "# %s %s %s (task %s, %s)\n", r.Workflow, r.Tool, r.Action, r.TaskID, r.Time)
			fmt.Print(r.Content)
			if r.Content != "" && !strings.HasSuffix(r.Content, "\n") {
				fmt.Println()
			}
		},
	}

	for _, c := range []*cobra.Command{list, show, create, update, run, state, events, reports, report} {
		c.Flags().StringP("output", "o", "", "Output format: json, yaml")
	}
	cmd.AddCommand(list, show, create, update, del, run, state, events, reports, report)
	return cmd
}
