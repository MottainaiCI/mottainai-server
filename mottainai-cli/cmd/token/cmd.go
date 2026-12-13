/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package token

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/spf13/cobra"
)

func NewTokenCommand(config *setting.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:   "token [command] [OPTIONS]",
		Short: "Manage tokens",
	}

	cmd.AddCommand(
		newTokenCreateCommand(config),
		newTokenListCommand(config),
		newTokenRemoveCommand(config),
		newTokenRenewCommand(config),
	)

	return cmd
}
