/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package user

import (
	"encoding/json"
	"fmt"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	cobra "github.com/spf13/cobra"
)

func newUserListCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "list [OPTIONS]",
		Short: "List users",
		Long: `List the users visible by you, a page at a time (--all reads all the
pages). In community mode the managers see also the users outside their
organizations (only id and name).

  $ mottainai-cli user list --search mario
  $ mottainai-cli user list --page 2 --page-size 50
  $ mottainai-cli user list --all -q
`,
		Args: cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			fetcher, err := utils.CreateClient(config)
			tools.CheckError(err)

			f := cmd.Flags()
			page, _ := f.GetInt("page")
			size, _ := f.GetInt("page-size")
			search, _ := f.GetString("search")
			all, _ := f.GetBool("all")
			quiet, _ := f.GetBool("quiet")
			jsonOut, _ := f.GetBool("json")

			var list []user.User
			var total int
			if all {
				list, err = client.UserListAll(fetcher, search, size)
				tools.CheckError(err)
				total = len(list)
			} else {
				p, err := client.UserListPage(fetcher, client.PageOpts{Page: page, PageSize: size, Search: search})
				tools.CheckError(err)
				list, total, page = p.Items, p.Total, p.Page
				if jsonOut {
					printJSON(p)
					return
				}
			}

			if jsonOut {
				printJSON(list)
				return
			}
			if quiet {
				for _, i := range list {
					fmt.Println(i.ID)
				}
				return
			}

			table := ui.NewTable("ID", "Name", "Email", "Admin", "Manager")
			for _, i := range list {
				table.Append(i.ID, i.Name, i.Email, i.Admin, i.Manager)
			}
			table.Render()
			if !all && len(list) < total {
				fmt.Printf("Page %d: %d of %d users (--page, --all).\n", page, len(list), total)
			}
		},
	}

	var flags = cmd.Flags()
	flags.BoolP("quiet", "q", false, "Quiet Output")
	flags.Bool("json", false, "JSON output")
	flags.Int("page", 1, "Page (from 1)")
	flags.Int("page-size", 0, "Users per page (default of the server)")
	flags.String("search", "", "Substring of the name")
	flags.Bool("all", false, "Read all the pages")

	return cmd
}

func printJSON(v interface{}) {
	data, _ := json.MarshalIndent(v, "", "  ")
	fmt.Println(string(data))
}
