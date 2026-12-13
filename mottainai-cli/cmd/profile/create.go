/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package profile

import (
	"fmt"
	"os"
	path "path/filepath"

	common "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	cobra "github.com/spf13/cobra"
	viper "github.com/spf13/viper"
)

func newProfileCreateCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "create <profile-name> <api-url> [api-key] [OPTIONS]",
		Short: "Create a new profile",
		Args:  cobra.RangeArgs(2, 3),
		Run: func(cmd *cobra.Command, args []string) {
			var err error
			var name, master, apikey, f string
			var conf common.ProfileConf
			var v *viper.Viper = config.Viper

			name = args[0]
			master = args[1]
			if len(args) == 3 {
				apikey = args[2]
			}

			if v.Get("profiles") == nil {
				// POST: No configuration file found

				conf = *common.NewProfileConf()
				err = conf.AddProfile(name, master, apikey)
				tools.CheckError(err)

			} else {
				// POST: A configuration file is already present.

				err = v.Unmarshal(&conf)
				tools.CheckError(err)

				p, _ := conf.GetProfile(name)
				if p != nil {
					fmt.Printf("Profile %s is already present.\n", name)
					return
				}

				err = conf.AddProfile(name, master, apikey)
				tools.CheckError(err)
			}

			// Create new viper configuration to avoid
			// write of command line arguments/settings
			viper := viper.New()
			viper.SetConfigType("yaml")
			viper.Set("profiles", conf.Profiles)

			if v.ConfigFileUsed() != "" {
				f = v.ConfigFileUsed()
			} else {

				f = fmt.Sprintf("%s/%s/%s.yml",
					common.GetHomeDir(),
					common.MCLI_HOME_PATH,
					common.MCLI_CONFIG_NAME)

				// Create directory where save file if doesn't exists
				if _, err := os.Stat(path.Dir(f)); os.IsNotExist(err) {
					err = os.MkdirAll(path.Dir(f), 0760)
					tools.CheckError(err)
				}
			}

			err = viper.WriteConfigAs(f)
			tools.CheckError(err)

			fmt.Printf("Profile %s with url %s added on file %s.\n",
				name, master, f)
		},
	}

	return cmd
}
