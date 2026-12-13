/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package simulate

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/spf13/cobra"
)

func NewSimulateCommand(config *setting.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:   "simulate [command] [OPTIONS]",
		Short: "Simulate Agent Command",
	}

	cmd.AddCommand(
		newSimulatePrintCommand(config),
	)

	return cmd
}
