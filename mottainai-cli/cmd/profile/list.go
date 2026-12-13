/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package profile

import (
	"fmt"

	common "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	cobra "github.com/spf13/cobra"
	viper "github.com/spf13/viper"
)

func newProfileListCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "list [OPTIONS]",
		Short: "List profiles",
		Args:  cobra.OnlyValidArgs,
		Run: func(cmd *cobra.Command, args []string) {
			var err error
			var v *viper.Viper = config.Viper

			if v.Get("profiles") == nil {
				fmt.Println("No profiles available.")
				return
			}

			var conf common.ProfileConf
			err = v.Unmarshal(&conf)
			tools.CheckError(err)

			if conf.Profiles == nil {
				fmt.Println("No profiles available.")
				return
			}
			table := ui.NewTable("Name", "Master URL", "ApiKey")

			for k, val := range conf.Profiles {
				table.Append(k, val.GetMaster(), val.GetApiKey())
			}

			table.Render()
		},
	}

	return cmd
}
