/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package cmd

import (
	"fmt"
	"os"

	s "github.com/MottainaiCI/mottainai-server/mottainai-scheduler/pkg/config"
	core "github.com/MottainaiCI/mottainai-server/mottainai-scheduler/pkg/core"

	cobra "github.com/spf13/cobra"
)

func newDaemonCommand(config *s.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "daemon",
		Short: "Start scheduler daemon.",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			var err error
			m := core.NewScheduler(config)
			err = m.Run()
			if err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
		},
	}

	return cmd
}
