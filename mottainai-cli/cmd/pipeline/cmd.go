/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package pipeline

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/spf13/cobra"
)

func NewPipelineCommand(config *setting.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:   "pipeline [command] [OPTIONS]",
		Short: "Manage Pipeline of Task",
	}

	cmd.AddCommand(
		newPipelineCreateCommand(config),
		newPipelineListCommand(config),
		newPipelineRemoveCommand(config),
		newPipelineShowCommand(config),
	)

	return cmd
}
