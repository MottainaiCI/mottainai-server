/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package org

import (
	"encoding/json"
	"fmt"
	"os"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	cobra "github.com/spf13/cobra"
)

func NewOrgCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:     "org [command] [OPTIONS]",
		Aliases: []string{"organization"},
		Short:   "Manage organizations",
		Long: `Manage organizations and their members.

Users are referenced by id: ` + "`mottainai-cli user list`" + ` shows the ids.
The projects of an organization are managed with ` + "`mottainai-cli project`" + `.

  $ mottainai-cli org create acme --description "ACME corp"
  $ mottainai-cli org member acme <user-id> admin
  $ mottainai-cli org show acme
`,
	}
	cmd.AddCommand(
		newListCommand(config),
		newCreateCommand(config),
		newShowCommand(config),
		newDeleteCommand(config),
		newMemberCommand(config),
		newAgentTokenCommand(config),
		newSchedulersCommand(config),
		newQuotasCommand(config),
		newNodesCommand(config),
		newIntegrationsCommand(config),
		newManagersCommand(config),
		newAuditCommand(config),
		newNamespaceBackendsCommand(config),
	)
	return cmd
}

func newClient(config *setting.Config) client.HttpClient {
	fetcher, err := utils.CreateClient(config)
	Fail(err)
	return fetcher
}

// Fail prints the error and exits.
func Fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err.Error())
		os.Exit(1)
	}
}

func PrintJSON(v interface{}) {
	data, _ := json.MarshalIndent(v, "", "  ")
	fmt.Println(string(data))
}

func isJSON(cmd *cobra.Command) bool {
	j, _ := cmd.Flags().GetBool("json")
	return j
}

func printOrg(o *organization.Organization) {
	fmt.Printf("Organization: %s\nID:           %s\n", o.Name, o.ID)
	if o.Description != "" {
		fmt.Printf("Description:  %s\n", o.Description)
	}
	fmt.Printf("Projects:     %d\n", len(o.Projects))

	table := ui.NewTable("User ID", "Role")
	for _, l := range []struct {
		role  string
		users []string
	}{{"manager", o.Managers}, {"member", o.Members}} {
		for _, u := range l.users {
			table.Append(u, l.role)
		}
	}
	table.Render()
}

func newCreateCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "create <name> [--description <text>]",
		Short: "Create an organization (you become its owner)",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			desc, _ := cmd.Flags().GetString("description")
			id, err := client.OrgCreate(newClient(config), args[0], desc)
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(map[string]string{"id": id, "name": args[0]})
				return
			}
			fmt.Printf("Organization %s created (id %s).\n", args[0], id)
		},
	}
	cmd.Flags().StringP("description", "d", "", "Description of the organization")
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newShowCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "show <org>",
		Short: "Show an organization and its members",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			o, err := client.OrgShow(newClient(config), args[0])
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(o)
				return
			}
			printOrg(o)
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newDeleteCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "delete <org>",
		Short: "Delete an organization (owners only)",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			Fail(client.OrgDelete(newClient(config), args[0]))
			if isJSON(cmd) {
				PrintJSON(map[string]string{"status": "ok"})
				return
			}
			fmt.Printf("Organization %s deleted.\n", args[0])
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newMemberCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "member <org> <user> <manager|member|none>",
		Short: "Set the role of an user in the organization (none removes the user)",
		Long: `Set the role of an user in the organization. The role none removes
the user. Only the managers of the organization can manage the roles and
promote other users to manager; the organization keeps at least one
manager. The members see only the projects (and the tasks) where they
are associated. The user is the name or the id (` + "`mottainai-cli user list`" + `).`,
		Args: cobra.ExactArgs(3),
		ValidArgsFunction: utils.CompleteArgs(config, utils.CompleteOrgs, utils.CompleteUsers,
			utils.CompleteValues("manager", "member", "none")),
		Run: func(cmd *cobra.Command, args []string) {
			switch args[2] {
			case "manager", "member", "none":
			default:
				Fail(fmt.Errorf("invalid role %s: use manager, member or none", args[2]))
			}
			o, err := client.OrgSetMember(newClient(config), args[0], args[1], args[2])
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(o)
				return
			}
			printOrg(o)
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}
