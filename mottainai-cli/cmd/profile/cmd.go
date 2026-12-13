/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package profile

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/spf13/cobra"
)

func NewProfileCommand(config *setting.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:   "profile [command] [OPTIONS]",
		Short: "Manage CLI Profiles",
	}

	cmd.AddCommand(
		newProfileListCommand(config),
		newProfileCreateCommand(config),
		newProfileRemoveCommand(config),
	)

	return cmd
}
