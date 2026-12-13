/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package secret

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/spf13/cobra"
)

func NewSecretCommand(config *setting.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:   "secret [command] [OPTIONS]",
		Short: "Manage secrets",
	}

	cmd.AddCommand(
		newSecretCreateCommand(config),
		newSecretListCommand(config),
		newSecretRemoveCommand(config),
		newSecretEditCommand(config),
	)

	return cmd
}
