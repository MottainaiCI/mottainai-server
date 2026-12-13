/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package node

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/spf13/cobra"
)

func NewNodeCommand(config *setting.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:   "node [command] [OPTIONS]",
		Short: "Manage the nodes of all the organizations (system administrators)",
		Long: `Manage the nodes of all the organizations (system administrators).

The nodes are created by the agents on the first keepalive with an agent
token of an organization (see "mottainai-cli org agent-token").`,
	}

	cmd.AddCommand(
		newNodeListCommand(config),
		newNodeShowCommand(config),
		newNodeRemoveCommand(config),
	)

	return cmd
}
