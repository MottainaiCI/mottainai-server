/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package settingcmd

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/spf13/cobra"
)

func NewSettingCommand(config *setting.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:   "setting [command] [OPTIONS]",
		Short: "Manage Infrastructure settings",
	}

	cmd.AddCommand(
		newSettingCreateCommand(config),
		newSettingListCommand(config),
		newSettingRemoveCommand(config),
		newSettingUpdateCommand(config),
	)

	return cmd
}
