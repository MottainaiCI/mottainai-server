/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package nodequeue

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/spf13/cobra"
)

func NewNodeQueueCommand(config *setting.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:   "nodequeue [command] [OPTIONS]",
		Short: "Manage node queues (devs only)",
	}

	cmd.AddCommand(
		newNodeQueueCreateCommand(config),
		newNodeQueueDeleteCommand(config),
		newNodeQueueListCommand(config),
		newNodeQueueShowCommand(config),
		newNodeQueueAddTaskCommand(config),
		newNodeQueueDelTaskCommand(config),
		newNodeQueueDeleteByIdCommand(config),
	)

	return cmd
}
