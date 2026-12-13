/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package cmd

import (
	"fmt"
	"os"

	server "github.com/MottainaiCI/mottainai-server/pkg/server"
	s "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
)

func newWebHookCommand(config *s.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "webhook",
		Short: "Start WebHook Server to run tasks against repositories",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			if err := server.StartServer(config, server.ModeWebHook, false); err != nil {
				fmt.Println("Error: " + err.Error())
				os.Exit(1)
			}
		},
	}

	return cmd
}
