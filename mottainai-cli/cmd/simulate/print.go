/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package simulate

import (
	"fmt"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	cobra "github.com/spf13/cobra"
)

func newSimulatePrintCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "print",
		Short: "Show configuration params",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {

			fmt.Println("===================================")
			fmt.Println("CONFIGURATION PARAMS:")
			fmt.Println("===================================")
			fmt.Println(config)
			fmt.Println("===================================")
			fmt.Println("")
			fmt.Println("===================================")
			fmt.Println("CONFIG SOURCE:")
			fmt.Println("===================================")
			fmt.Println("remote-config: ", config.Viper.Get("etcd-config"))
			if config.Viper.GetBool("etcd-config") {
				fmt.Println("Etcd Server: ", config.Viper.Get("etcd-endpoint"))
				fmt.Println("Etcd Keyring: ", config.Viper.Get("etcd-keyring"))
				fmt.Println("Etcd Path: ", config.Viper.Get("config"))
			} else {
				fmt.Println("Config File: ", config.Viper.Get("config"))
			}
			fmt.Println("===================================")
		},
	}

	return cmd
}
