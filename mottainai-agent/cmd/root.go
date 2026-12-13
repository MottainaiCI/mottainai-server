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

	common "github.com/MottainaiCI/mottainai-server/mottainai-agent/common"
	s "github.com/MottainaiCI/mottainai-server/pkg/settings"
	viper "github.com/spf13/viper"
)

const (
	agentName = `Mottainai Agent - Task/Job Agent
Copyright © 2017-2026 Mottainai

`
	agentExamples = ""
)

func initConfig(config *s.Config) {
	// Set env variable
	config.Viper.SetEnvPrefix(common.MAGENT_ENV_PREFIX)
	config.Viper.BindEnv("config")
	config.Viper.SetDefault("config", common.MAGENT_DEF_CONFFILE)
	config.Viper.SetDefault("etcd-config", false)
	config.Viper.AutomaticEnv()

	// Create EnvKey Replacer for handle complex structure
	replacer := strings.NewReplacer(".", "__")
	config.Viper.SetEnvKeyReplacer(replacer)
	config.Viper.SetTypeByDefaultValue(true)

	//config.Unmarshal()
}

func initCommand(rootCmd *cobra.Command, config *s.Config) {
	var pflags = rootCmd.PersistentFlags()

	pflags.StringP("config", "c", common.MAGENT_DEF_CONFFILE,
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
		newAgentCommand(config),
		newHealthcheckCommand(config),
		newPrintCommand(config),
	)
}

func Execute() {
	// Create Main Instance Config object
	var config *s.Config = s.NewConfig(nil)

	initConfig(config)

	var rootCmd = &cobra.Command{
		Short:        agentName,
		Version:      fmt.Sprintf("%s-g%s %s %s", s.MOTTAINAI_VERSION, s.BuildCommit, s.BuildTime, s.BuildGoVersion),
		Example:      agentExamples,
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
			config.WarnIfConfigNotFound("mottainai-agent")
		},
	}

	initCommand(rootCmd, config)

	// Start command execution
	if err := rootCmd.Execute(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}
