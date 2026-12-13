/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package cmd

import (
	"fmt"

	s "github.com/MottainaiCI/mottainai-server/mottainai-scheduler/pkg/config"
	cobra "github.com/spf13/cobra"
)

func newPrintCommand(config *s.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "print",
		Short: "Show configuration params",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Println(config)
		},
	}

	return cmd
}
