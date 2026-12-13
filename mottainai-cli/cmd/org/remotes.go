/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package org

import (
	"strconv"
	"strings"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	cobra "github.com/spf13/cobra"
)

func newRemotesCommand(config *setting.Config) *cobra.Command {
	var node, name string
	var cmd = &cobra.Command{
		Use:     "remotes <org> [--node <node-id>] [--name <remote>]",
		Aliases: []string{"remote"},
		Short:   "List the ssh remotes of the agents of the organization",
		Long: `List the ssh remotes (ssh-compose) declared by the agents of the
organization at their registration: the tasks of type ssh and the ssh-compose
workflows select them with the field remote.

  $ mottainai-cli org nodes remotes acme
  $ mottainai-cli org nodes remotes acme --name builder1
  $ mottainai-cli org nodes remotes acme --node <node-id>
`,
		Args: cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			var list []nodes.Remote
			Fail(client.RemoteList(newClient(config), args[0], node, name, &list))
			if isJSON(cmd) {
				PrintJSON(list)
				return
			}
			table := ui.NewTable("Name", "Host", "Port", "User", "Auth", "Chain", "Default", "Node", "Hostname", "Updated")
			table.ColorStatus = false
			for _, r := range list {
				def := ""
				if r.Default {
					def = "yes"
				}
				table.Append(r.Name, r.Host, strconv.Itoa(r.Port), r.User, r.AuthMethod,
					strings.Join(r.Chain, ","), def, r.NodeDocID, r.Hostname, r.UpdatedTime)
			}
			table.Render()
		},
	}
	cmd.Flags().StringVar(&node, "node", "", "Only the remotes of the node (document id)")
	cmd.Flags().StringVar(&name, "name", "", "Only the remotes with this name")
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}
