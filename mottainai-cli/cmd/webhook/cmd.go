/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package webhook

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/spf13/cobra"
)

func NewWebHookCommand(config *setting.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:   "webhook [command] [OPTIONS]",
		Short: "Manage webhooks",
	}

	cmd.AddCommand(
		newWebHookCreateCommand(config),
		newWebHookListCommand(config),
		newWebHookRemoveCommand(config),
		newWebHookDeleteCommand(config),
		newWebHookUpdateCommand(config),
		newWebHookEditCommand(config),
	)

	return cmd
}
