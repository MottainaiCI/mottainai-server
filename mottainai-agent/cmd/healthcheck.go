/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package cmd

import (
	"fmt"
	"os"

	"github.com/MottainaiCI/mottainai-server/pkg/mottainai"
	s "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/spf13/cobra"
)

func newHealthcheckCommand(config *s.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:   "health [OPTIONS]",
		Short: "Start HealthCheck service",
		Args:  cobra.OnlyValidArgs,
		Run: func(cmd *cobra.Command, args []string) {

			var err error
			var oneshot, force bool

			oneshot, err = cmd.Flags().GetBool("oneshot")
			if err != nil {
				panic(err)
			}
			force, err = cmd.Flags().GetBool("force")
			if err != nil {
				panic(err)
			}

			m := mottainai.NewAgent(config)
			if oneshot {
				if err := m.HealthCheckSetup(force); err != nil {
					fmt.Fprintln(os.Stderr, err)
					os.Exit(1)
				}
				if force || !m.AgentIsBusy() {
					m.HealthClean(force)
				}
			} else {
				if err := m.HealthCheckRun(force); err != nil {
					fmt.Fprintln(os.Stderr, err)
					os.Exit(1)
				}
			}
		},
	}

	var flags = cmd.Flags()
	flags.BoolP("oneshot", "o", false, "Execute once")
	flags.BoolP("force", "f", false, "Do not check for agent state (oneshot)")

	return cmd
}
