/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package project

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	orgcmd "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/org"
	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	prj "github.com/MottainaiCI/mottainai-server/pkg/project"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	citasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	cobra "github.com/spf13/cobra"
)

var (
	fail      = orgcmd.Fail
	printJSON = orgcmd.PrintJSON
)

func NewProjectCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "project [command] [OPTIONS]",
		Short: "Manage the projects of the organizations",
		Long: `Manage the projects of an organization: members, linked resources
(namespaces, storages, secrets, webhooks), tasks and pipelines.

Users are referenced by id: ` + "`mottainai-cli user list`" + ` shows the ids.
Tasks are created inside a project with
` + "`mottainai-cli task create --project <org>/<project> ...`" + `.

  $ mottainai-cli project create acme web --visibility public
  $ mottainai-cli project member acme web <user-id> member
  $ mottainai-cli project link acme web storage <storage-id>
  $ mottainai-cli project tasks acme web
`,
	}
	cmd.AddCommand(
		newListCommand(config),
		newCreateCommand(config),
		newShowCommand(config),
		newUpdateCommand(config),
		newDeleteCommand(config),
		newMemberCommand(config),
		newLinkCommand(config, true),
		newLinkCommand(config, false),
		newTasksCommand(config),
		newPipelinesCommand(config),
	)
	return cmd
}

func newClient(config *setting.Config) client.HttpClient {
	fetcher, err := utils.CreateClient(config)
	fail(err)
	return fetcher
}

func isJSON(cmd *cobra.Command) bool {
	j, _ := cmd.Flags().GetBool("json")
	return j
}

func checkVisibility(v string) {
	switch v {
	case "", prj.VisibilityPrivate, prj.VisibilityPublic:
	default:
		fail(fmt.Errorf("invalid visibility %s: use private or public", v))
	}
}

func fmtTime(s string) string {
	if t, err := time.Parse("20060102150405", s); err == nil {
		return t.Format(time.RFC3339)
	}
	return s
}

func printProject(org string, p *prj.Project) {
	fmt.Printf("Project:      %s/%s\nID:           %s\nVisibility:   %s\n", org, p.Name, p.ID, p.Visibility)
	if p.Description != "" {
		fmt.Printf("Description:  %s\n", p.Description)
	}
	if p.Owner != "" {
		fmt.Printf("Owner:        %s\n", p.Owner)
	}
	if p.UpdatedTime != "" {
		fmt.Printf("Updated:      %s\n", fmtTime(p.UpdatedTime))
	}

	fmt.Println("\nMembers:")
	members := ui.NewTable("User ID", "Role")
	for _, u := range p.Admins {
		members.Append(u, "admin")
	}
	for _, u := range p.Members {
		members.Append(u, "member")
	}
	members.Render()

	fmt.Println("\nLinked resources:")
	res := ui.NewTable("Kind", "ID")
	for _, l := range []struct {
		kind string
		ids  []string
	}{
		{prj.ResourceNamespace, p.Namespaces},
		{prj.ResourceStorage, p.Storages},
		{prj.ResourceSecret, p.Secrets},
		{prj.ResourceWebhook, p.Webhooks},
	} {
		for _, id := range l.ids {
			res.Append(l.kind, id)
		}
	}
	res.Render()
}

func newListCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "list <org>",
		Short: "List the projects of an organization visible to you",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			list, err := client.ProjectList(newClient(config), args[0])
			fail(err)
			if isJSON(cmd) {
				printJSON(list)
				return
			}
			if q, _ := cmd.Flags().GetBool("quiet"); q {
				for _, p := range list {
					fmt.Println(p.Name)
				}
				return
			}
			table := ui.NewTable("Name", "ID", "Visibility", "Description", "Members", "Resources")
			for _, p := range list {
				res := len(p.Namespaces) + len(p.Storages) + len(p.Secrets) + len(p.Webhooks)
				table.Append(p.Name, p.ID, p.Visibility, p.Description,
					strconv.Itoa(len(p.Admins)+len(p.Members)), strconv.Itoa(res))
			}
			table.Render()
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	cmd.Flags().BoolP("quiet", "q", false, "Print only the names")
	return cmd
}

func newCreateCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "create <org> <name> [--description <text>] [--visibility private|public]",
		Short: "Create a project in an organization",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			spec := client.ProjectSpec{Name: args[1]}
			spec.Description, _ = cmd.Flags().GetString("description")
			spec.Visibility, _ = cmd.Flags().GetString("visibility")
			checkVisibility(spec.Visibility)
			id, err := client.ProjectCreate(newClient(config), args[0], spec)
			fail(err)
			if isJSON(cmd) {
				printJSON(map[string]string{"id": id, "name": args[0] + "/" + args[1]})
				return
			}
			fmt.Printf("Project %s/%s created (id %s).\n", args[0], args[1], id)
		},
	}
	cmd.Flags().StringP("description", "d", "", "Description of the project")
	cmd.Flags().String("visibility", prj.VisibilityPrivate,
		"private (users associated to the project and managers of the organization) or public (logged users)")
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newShowCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "show <org> <project>",
		Short: "Show a project with members and linked resources",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			p, err := client.ProjectShow(newClient(config), args[0], args[1])
			fail(err)
			if isJSON(cmd) {
				printJSON(p)
				return
			}
			printProject(args[0], p)
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newUpdateCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "update <org> <project> [--description <text>] [--visibility private|public]",
		Short: "Update description and visibility of a project",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			spec := client.ProjectSpec{}
			spec.Description, _ = cmd.Flags().GetString("description")
			spec.Visibility, _ = cmd.Flags().GetString("visibility")
			if spec.Description == "" && spec.Visibility == "" {
				fail(fmt.Errorf("nothing to update: use --description and/or --visibility"))
			}
			checkVisibility(spec.Visibility)
			p, err := client.ProjectUpdate(newClient(config), args[0], args[1], spec)
			fail(err)
			if isJSON(cmd) {
				printJSON(p)
				return
			}
			printProject(args[0], p)
		},
	}
	cmd.Flags().StringP("description", "d", "", "New description of the project")
	cmd.Flags().String("visibility", "", "New visibility: private or public")
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newDeleteCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "delete <org> <project>",
		Short: "Delete a project",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			fail(client.ProjectDelete(newClient(config), args[0], args[1]))
			if isJSON(cmd) {
				printJSON(map[string]string{"status": "ok"})
				return
			}
			fmt.Printf("Project %s/%s deleted.\n", args[0], args[1])
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newMemberCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "member <org> <project> <user> <admin|member|none>",
		Short: "Set the role of an user in the project (none removes the user)",
		Long: `Set the role of an user in the project: admin, member (write access)
or none to remove the user. The user is the name or the id (` + "`mottainai-cli user list`" + `).`,
		Args: cobra.ExactArgs(4),
		ValidArgsFunction: utils.CompleteArgs(config, utils.CompleteOrgs, utils.CompleteProjects,
			utils.CompleteUsers, utils.CompleteValues("admin", "member", "none")),
		Run: func(cmd *cobra.Command, args []string) {
			switch args[3] {
			case "admin", "member", "none":
			default:
				fail(fmt.Errorf("invalid role %s: use admin, member or none", args[3]))
			}
			p, err := client.ProjectSetMember(newClient(config), args[0], args[1], args[2], args[3])
			fail(err)
			if isJSON(cmd) {
				printJSON(p)
				return
			}
			printProject(args[0], p)
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newLinkCommand(config *setting.Config, link bool) *cobra.Command {
	use, short := "link", "Link a resource to the project (only the owner of the resource can)"
	if !link {
		use, short = "unlink", "Unlink a resource from the project"
	}
	kinds := []string{prj.ResourceNamespace, prj.ResourceStorage, prj.ResourceSecret, prj.ResourceWebhook}
	var cmd = &cobra.Command{
		Use:   use + " <org> <project> <" + strings.Join(kinds, "|") + "> <id>",
		Short: short,
		Long: short + `.
The id is the namespace name or the storage/secret/webhook id.`,
		Args: cobra.ExactArgs(4),
		Run: func(cmd *cobra.Command, args []string) {
			valid := false
			for _, k := range kinds {
				valid = valid || k == args[2]
			}
			if !valid {
				fail(fmt.Errorf("invalid resource kind %s: use %s", args[2], strings.Join(kinds, ", ")))
			}
			p, err := client.ProjectLinkResource(newClient(config), args[0], args[1], args[2], args[3], link)
			fail(err)
			if isJSON(cmd) {
				printJSON(p)
				return
			}
			printProject(args[0], p)
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newTasksCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "tasks <org> <project>",
		Short: "List the tasks of a project",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			tasks := []citasks.Task{}
			fail(client.ProjectTasks(newClient(config), args[0], args[1], &tasks))
			if isJSON(cmd) {
				printJSON(tasks)
				return
			}
			if q, _ := cmd.Flags().GetBool("quiet"); q {
				for _, t := range tasks {
					fmt.Println(t.ID)
				}
				return
			}
			sort.Slice(tasks, func(i, j int) bool { return tasks[i].CreatedTime > tasks[j].CreatedTime })
			table := ui.NewTable("ID", "Name", "Status", "Result", "Created", "Image", "Owner")
			for _, t := range tasks {
				table.Append(t.ID, t.Name, t.Status, t.Result,
					fmtTime(t.CreatedTime), t.Image, t.Owner)
			}
			table.Render()
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	cmd.Flags().BoolP("quiet", "q", false, "Print only the ids")
	return cmd
}

func newPipelinesCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "pipelines <org> <project>",
		Short: "List the pipelines of a project",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			list := []citasks.Pipeline{}
			fail(client.ProjectPipelines(newClient(config), args[0], args[1], &list))
			if isJSON(cmd) {
				printJSON(list)
				return
			}
			if q, _ := cmd.Flags().GetBool("quiet"); q {
				for _, p := range list {
					fmt.Println(p.ID)
				}
				return
			}
			sort.Slice(list, func(i, j int) bool { return list[i].CreatedTime > list[j].CreatedTime })
			table := ui.NewTable("ID", "Name", "Tasks", "Created", "End", "Owner")
			for _, p := range list {
				table.Append(p.ID, p.Name, strconv.Itoa(len(p.Tasks)),
					fmtTime(p.CreatedTime), fmtTime(p.EndTime), p.Owner)
			}
			table.Render()
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	cmd.Flags().BoolP("quiet", "q", false, "Print only the ids")
	return cmd
}
