/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package debug

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/spf13/cobra"
)

func NewDebugCommand(config *setting.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:   "debug [command] [OPTIONS]",
		Short: "Debug Knife",
	}

	cmd.AddCommand(
		newDebugConfigCommand(config),
	)

	return cmd
}
