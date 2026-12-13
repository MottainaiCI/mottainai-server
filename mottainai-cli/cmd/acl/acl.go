/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package acl

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	aclpkg "github.com/MottainaiCI/mottainai-server/pkg/acl"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	cobra "github.com/spf13/cobra"
)

func NewACLCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "acl [command] [OPTIONS]",
		Short: "Manage the ACL of namespaces, storages and secrets",
		Long: `Manage the access control lists of namespaces, storages and secrets.

The resource is the id of the namespace, storage or secret. Namespaces
and storages belong to their organization: the entries grant the access
to users (id or name) and projects of the same organization and, for the
storages, to the agent tokens of the organization. The namespaces have
visibility private or public.

  $ mottainai-cli acl set namespace <namespace-id> --visibility private \
      --grant project:<project-id>:read --grant user:carol:write
  $ mottainai-cli acl set storage <storage-id> --grant agent:<agent-token-id>:read
  $ mottainai-cli acl show storage <storage-id>
  $ mottainai-cli acl list --org acme
`,
	}
	cmd.AddCommand(
		newShowCommand(config),
		newSetCommand(config),
		newDeleteCommand(config),
		newListCommand(config),
	)
	return cmd
}

func newClient(config *setting.Config) client.HttpClient {
	fetcher, err := utils.CreateClient(config)
	if err != nil {
		fmt.Println(err.Error())
		os.Exit(1)
	}
	return fetcher
}

func checkKind(k string) {
	if _, err := aclpkg.NewKind(k); err != nil {
		fmt.Println(err.Error())
		os.Exit(1)
	}
}

func printJSON(v interface{}) {
	data, _ := json.MarshalIndent(v, "", "  ")
	fmt.Println(string(data))
}

func printEntries(a *client.ResourceACL) {
	fmt.Printf("Resource:   %s %s\nVisibility: %s\n", a.Kind, a.Resource, a.Visibility)
	table := ui.NewTable("Subject", "ID", "Permission")
	for _, e := range a.Entries {
		table.Append(e.Subject, e.ID, e.Perm)
	}
	table.Render()
}

func newShowCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "show <namespace|storage|secret> <resource>",
		Short: "Show the ACL of a resource",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			checkKind(args[0])
			v, err := client.ACLShow(newClient(config), args[0], args[1])
			tools.CheckError(err)
			if j, _ := cmd.Flags().GetBool("json"); j {
				printJSON(v)
				return
			}
			fmt.Printf("Your permission: %s\n", v.Permission)
			if v.ACL == nil {
				fmt.Println("No ACL configured: default access rules.")
				return
			}
			fmt.Printf("Organization: %s\n", v.Org)
			printEntries(v.ACL)
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newSetCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "set <namespace|storage|secret> <resource> [OPTIONS]",
		Short: "Configure the ACL of a resource (replaces the entries)",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			checkKind(args[0])
			spec := client.ACLSpec{Entries: []client.ACLEntry{}}
			spec.Org, _ = cmd.Flags().GetString("org")
			spec.Visibility, _ = cmd.Flags().GetString("visibility")
			grants, _ := cmd.Flags().GetStringArray("grant")
			for _, g := range grants {
				e, err := aclpkg.ParseEntry(g)
				if err != nil {
					fmt.Println(err.Error())
					os.Exit(1)
				}
				spec.Entries = append(spec.Entries, client.ACLEntry{Subject: e.Subject, ID: e.ID, Perm: e.Perm})
			}

			a, err := client.ACLSet(newClient(config), args[0], args[1], spec)
			tools.CheckError(err)
			if j, _ := cmd.Flags().GetBool("json"); j {
				printJSON(a)
				return
			}
			printEntries(a)
		},
	}
	flags := cmd.Flags()
	flags.String("org", "", "Organization that administers the resource (mandatory the first time)")
	flags.String("visibility", "", "private, internal (organization members) or public (logged users)")
	flags.StringArrayP("grant", "g", []string{},
		"Entry <user|org|project|agent>:<id>:<read|write|admin> (repeatable)")
	flags.Bool("json", false, "JSON output")
	return cmd
}

func newDeleteCommand(config *setting.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <namespace|storage|secret> <resource>",
		Short: "Remove the ACL of a resource (default access rules)",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			checkKind(args[0])
			tools.CheckError(client.ACLDelete(newClient(config), args[0], args[1]))
			fmt.Println("ACL removed.")
		},
	}
}

func newListCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "list --org <organization>",
		Short: "List the ACLs administered by an organization",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			org, _ := cmd.Flags().GetString("org")
			if org == "" {
				fmt.Println("Missing --org")
				os.Exit(1)
			}
			list, err := client.ACLListByOrg(newClient(config), org)
			tools.CheckError(err)
			if j, _ := cmd.Flags().GetBool("json"); j {
				printJSON(list)
				return
			}
			table := ui.NewTable("Kind", "Resource", "Visibility", "Entries")
			for _, a := range list {
				entries := []string{}
				for _, e := range a.Entries {
					entries = append(entries, e.Subject+":"+e.ID+":"+e.Perm)
				}
				table.Append(a.Kind, a.Resource, a.Visibility, strings.Join(entries, "\n"))
			}
			table.Render()
		},
	}
	cmd.Flags().String("org", "", "Organization name")
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}
