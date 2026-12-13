/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package profile

import (
	"fmt"

	common "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	cobra "github.com/spf13/cobra"
	viper "github.com/spf13/viper"
)

func newProfileRemoveCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "remove <profile-name> [OPTIONS]",
		Short: "Remove a profile",
		Args:  cobra.RangeArgs(1, 1),
		Run: func(cmd *cobra.Command, args []string) {
			var err error
			var name, f string
			var conf common.ProfileConf
			var p *common.Profile
			var v *viper.Viper = config.Viper

			name = args[0]

			if v.Get("profiles") == nil {
				// POST: No configuration file found

				fmt.Printf("Profile %s is not present.\n", name)
				return

			} else {
				// POST: A configuration file is already present.

				err = v.Unmarshal(&conf)
				tools.CheckError(err)

				p, _ = conf.GetProfile(name)
				if p == nil {
					fmt.Printf("Profile %s is not present.\n", name)
					return
				}

				p = conf.RemoveProfile(name)
			}

			// Create new viper configuration to avoid
			// write of command line arguments/settings
			viper := viper.New()
			viper.SetConfigType("yaml")
			viper.Set("profiles", conf.Profiles)

			f = v.ConfigFileUsed()

			err = viper.WriteConfigAs(f)
			tools.CheckError(err)

			fmt.Printf("Profile %s with master %s removed correctly.\n",
				name, p.GetMaster())
		},
	}

	return cmd
}
