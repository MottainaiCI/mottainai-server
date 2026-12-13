/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package task

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/spf13/cobra"
)

func NewTaskCommand(config *setting.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:   "task [command] [OPTIONS]",
		Short: "Manage tasks",
	}

	cmd.AddCommand(
		newTaskArtefactsCommand(config),
		newTaskAttachCommand(config),
		newTaskCloneCommand(config),
		newTaskCreateCommand(config),
		newTaskDownloadCommand(config),
		newTaskListCommand(config),
		newTaskLogCommand(config),
		newTaskRemoveCommand(config),
		newTaskShowCommand(config),
		newTaskStartCommand(config),
		newTaskStopCommand(config),
		newTaskMonitorCommand(config),
		//newTaskPlayCommand(),
		newCompileCommand(config),
	)

	return cmd
}
