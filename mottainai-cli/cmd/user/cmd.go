/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package user

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/spf13/cobra"
)

func NewUserCommand(config *setting.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:   "user [command] [OPTIONS]",
		Short: "Manage users",
	}

	cmd.AddCommand(
		newUserCreateCommand(config),
		newUserSetCommand(config),
		newUserListCommand(config),
		newUserRemoveCommand(config),
		newUserShowCommand(config),
		newUserEditCommand(config),
		newUserPasswordCommand(config),
	)

	return cmd
}
