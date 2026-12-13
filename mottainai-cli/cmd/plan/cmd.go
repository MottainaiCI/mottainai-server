/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package plan

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/spf13/cobra"
)

func NewPlanCommand(config *setting.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:   "plan [command] [OPTIONS]",
		Short: "Manage Planning of Task",
	}

	cmd.AddCommand(
		newPlanCreateCommand(config),
		newPlanListCommand(config),
		newPlanRemoveCommand(config),
		newPlanShowCommand(config),
	)

	return cmd
}
