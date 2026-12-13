/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package queue

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/spf13/cobra"
)

func NewQueueCommand(config *setting.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:   "queue [command] [OPTIONS]",
		Short: "Manage queues",
	}

	cmd.AddCommand(
		newQueueListCommand(config),
		newQueueCreateCommand(config),
		newQueueDeleteCommand(config),
		newQueueAddTaskInProgressCommand(config),
		newQueueDelTaskInProgressCommand(config),
		newQueueAddTaskInWaitingCommand(config),
		newQueueDelTaskInWaitingCommand(config),
		newQueueGetQidCommand(config),
		newQueueAddPipelineInWaitingCommand(config),
		newQueueDelPipelineInWaitingCommand(config),
		newQueueAddPipelineInProgressCommand(config),
		newQueueDelPipelineInProgressCommand(config),
		newQueueReset(config),
	)

	return cmd
}
