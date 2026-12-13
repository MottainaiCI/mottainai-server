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

func newDaemonCommand(config *s.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "daemon",
		Short: "Start the server (API, files and web UI assets)",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			setupAdmin, _ := cmd.Flags().GetBool("setup-admin-user")

			if err := server.StartServer(config, server.ModeAPI, setupAdmin); err != nil {
				fmt.Println("Error: " + err.Error())
				os.Exit(1)
			}
		},
	}
	flags := cmd.Flags()
	flags.Bool("setup-admin-user", false, `Create the superadmin if no superadmin is present (bootstrap).

The bootstrap is executed once: the first instance takes an atomic lock
on the database, the other instances started with this option skip it.

Use variables:
MOTTAINAI_ADMIN_USER
MOTTAINAI_ADMIN_EMAIL
MOTTAINAI_ADMIN_PASS              plain password, or
MOTTAINAI_ADMIN_PASS_FILE         password encrypted with
                                  lxd-compose security encrypt --secrets-file
MOTTAINAI_ADMIN_PASS_KEY          base64 key of the file (lxd-compose security genkey), or
MOTTAINAI_ADMIN_PASS_KEY_FILE     file with the base64 key
`)

	return cmd
}
