/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package cmd

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	setting "github.com/MottainaiCI/mottainai-server/mottainai-scheduler/pkg/config"
	msetting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	viper "github.com/spf13/viper"
)

const (
	schedulerName = `Mottainai Scheduler - Task/Pipeline Scheduler
Copyright © 2017-2026 Mottainai

`
	schedulerExamples = ""
)

func initConfig(config *setting.Config) {
	// Set env variable
	config.Viper.SetEnvPrefix(setting.MOTTAINAI_SCHED_ENV_PREFIX)
	config.Viper.BindEnv("config")
	config.Viper.SetDefault("config", setting.MOTTAINAI_SCHED_CONFIGNAME)
	config.Viper.SetDefault("etcd-config", false)
	config.Viper.AutomaticEnv()

	// Create EnvKey Replacer for handle complex structure
	replacer := strings.NewReplacer(".", "__")
	config.Viper.SetEnvKeyReplacer(replacer)
	config.Viper.SetTypeByDefaultValue(true)
}

func initCommand(rootCmd *cobra.Command, config *setting.Config) {
	var pflags = rootCmd.PersistentFlags()

	pflags.StringP("config", "c", setting.MOTTAINAI_SCHED_CONFIGNAME,
		"Mottainai Agent configuration file or Etcd path")
	pflags.BoolP("remote-config", "r", false,
		"Enable etcd remote config provider")
	pflags.StringP("etcd-endpoint", "e", "http://127.0.0.1:4001",
		"Etcd Server Address")
	pflags.String("etcd-keyring", "",
		"Etcd Keyring (Ex: /etc/secrets/mykeyring.gpg)")

	config.Viper.BindPFlag("config", pflags.Lookup("config"))
	config.Viper.BindPFlag("etcd-config", pflags.Lookup("remote-config"))
	config.Viper.BindPFlag("etcd-endpoint", pflags.Lookup("etcd-endpoint"))
	config.Viper.BindPFlag("etcd-keyring", pflags.Lookup("etcd-keyring"))

	rootCmd.AddCommand(
		newPrintCommand(config),
		newDaemonCommand(config),
	)
}

func Execute() {
	// Create Main Instance Config object
	var config *setting.Config = setting.NewConfig(nil)

	initConfig(config)

	var rootCmd = &cobra.Command{
		Short: schedulerName,
		Version: fmt.Sprintf("%s-g%s %s %s",
			msetting.MOTTAINAI_VERSION, msetting.BuildCommit, msetting.BuildTime, msetting.BuildGoVersion),
		Example:      schedulerExamples,
		Args:         cobra.OnlyValidArgs,
		SilenceUsage: true,
		PreRun: func(cmd *cobra.Command, args []string) {
			if len(args) == 0 {
				cmd.Help()
				os.Exit(0)
			}
		},
		Run: func(cmd *cobra.Command, args []string) {
		},
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			var err error
			var v *viper.Viper = config.Viper

			if v.GetBool("etcd-config") {
				if v.Get("etcd-keyring") != "" {
					v.AddSecureRemoteProvider("etcd", v.GetString("etcd-endpoint"),
						v.GetString("config"), v.GetString("etcd-keyring"))
				} else {
					v.AddRemoteProvider("etcd", v.GetString("etcd-endpoint"),
						v.GetString("config"))
				}
				v.SetConfigType("yml")
			} else {
				v.SetConfigFile(v.Get("config").(string))
			}

			// Parse configuration file
			if err = config.Unmarshal(); err != nil {
				fmt.Fprintln(os.Stderr, "Error:", err.Error())
				os.Exit(1)
			}
			if config.ConfigNotFound {
				fmt.Fprintf(os.Stderr, "WARNING: configuration file %s not found: "+
					"mottainai-scheduler uses the defaults and the environment variables\n",
					config.Viper.GetString("config"))
			}
		},
	}

	initCommand(rootCmd, config)

	// Start command execution
	if err := rootCmd.Execute(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}
