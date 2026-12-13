/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package debug

import (
	"fmt"

	common "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	cobra "github.com/spf13/cobra"
)

func title(t string) string {
	return fmt.Sprintf("%s\n%s\n%s",
		"=========================================",
		t,
		"=========================================",
	)
}

func newDebugConfigCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "config",
		Short: "Show configuration params",
		Args:  cobra.OnlyValidArgs,
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Println(common.MCLI_HEADER)
			fmt.Println("")
			fmt.Println(fmt.Sprintf("%s\n%s\n",
				title("General Options:"), config.General.String()))

			fmt.Println(title("Mottainai Server Options:"))
			fmt.Println(fmt.Sprintf("profile: %s", config.Viper.GetString("profile")))
			fmt.Println(fmt.Sprintf("master:  %s", config.Viper.GetString("master")))
			if config.Viper.GetBool("all") {
				fmt.Println(fmt.Sprintf("\n%s\n%s\n",
					title("Mottainai Agent Options:"), config.Agent.String()))
			}
		},
	}

	var flags = cmd.Flags()

	flags.BoolP("all", "a", false, "Additional options for agent mode.")
	config.Viper.BindPFlag("all", flags.Lookup("all"))

	return cmd
}
