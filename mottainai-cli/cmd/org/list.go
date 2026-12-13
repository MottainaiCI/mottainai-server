/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package org

import (
	"fmt"
	"strconv"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	cobra "github.com/spf13/cobra"
)

// AddPageFlags adds the flags of the paginated lists.
func AddPageFlags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.Int("page", 1, "Page (from 1)")
	f.Int("page-size", 0, "Items per page (default of the server)")
	f.String("search", "", "Substring of the name")
}

// PageFromFlags returns the options of the paginated lists.
func PageFromFlags(cmd *cobra.Command) client.PageOpts {
	f := cmd.Flags()
	p := client.PageOpts{}
	p.Page, _ = f.GetInt("page")
	p.PageSize, _ = f.GetInt("page-size")
	p.Search, _ = f.GetString("search")
	return p
}

// PrintPageFooter prints the position of the page when there are more
// items than the shown ones.
func PrintPageFooter(page, shown, total int) {
	if shown < total {
		fmt.Printf("Page %d: %d of %d (--page, --page-size).\n", page, shown, total)
	}
}

func newListCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "list [--all] [--search <text>] [--page N] [--page-size N]",
		Short: "List the organizations where you are a member",
		Long: `List the organizations where you are a member, a page at a time.
With --all (community mode of the server) the directory of all the
organizations of the platform: your role is shown in the column role
(empty when you aren't a member).

  $ mottainai-cli org list
  $ mottainai-cli org list --all --search acme
`,
		Args: cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			all, _ := cmd.Flags().GetBool("all")
			p, err := client.OrgListPage(newClient(config), PageFromFlags(cmd), all)
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(p)
				return
			}
			if q, _ := cmd.Flags().GetBool("quiet"); q {
				for _, o := range p.Items {
					fmt.Println(o.Name)
				}
				return
			}
			table := ui.NewTable("Name", "ID", "Role", "Description", "Projects", "Members")
			table.ColorStatus = false
			for _, o := range p.Items {
				members := len(o.Managers) + len(o.Members)
				table.Append(o.Name, o.ID, o.Role, o.Description,
					strconv.Itoa(len(o.Projects)), strconv.Itoa(members))
			}
			table.Render()
			PrintPageFooter(p.Page, len(p.Items), p.Total)
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	cmd.Flags().BoolP("quiet", "q", false, "Print only the names")
	cmd.Flags().Bool("all", false, "Directory of all the organizations (community mode)")
	AddPageFlags(cmd)
	return cmd
}

func newManagersCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "managers <org>",
		Short: "List the managers of the organization (visible to the members)",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			var list []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			}
			Fail(client.OrgManagers(newClient(config), args[0], &list))
			if isJSON(cmd) {
				PrintJSON(list)
				return
			}
			table := ui.NewTable("User ID", "Name")
			for _, u := range list {
				table.Append(u.ID, u.Name)
			}
			table.Render()
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}
