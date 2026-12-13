/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package tuicmd contains the command of the terminal UI.
package tuicmd

import (
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	common "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	tui "github.com/MottainaiCI/mottainai-server/mottainai-cli/tui"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
)

// NewTuiCommand returns the command "tui".
func NewTuiCommand(config *setting.Config) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "tui [resource] [arg]",
		Aliases: []string{"monitor", "top"},
		Short:   "Monitor and manage the server from the terminal (k9s like)",
		Long: `Interactive terminal UI to monitor and manage a Mottainai server with the
principles of the Kubernetes tools:

  :<resource> [arg]  switch view (tasks, pipelines, nodes, queues, orgs,
                     projects, namespaces, storages, schedulers, instances,
                     users, contexts) with short names (:t, :no, :q, :ns...)
  :pulse             dashboard with charts of tasks, agents and queues
  :org <name>        scope the views to an organization (0 for all)
  :ctx <name>        switch context (profile of the CLI)
  /                  filter, d describe (YAML), l logs, ctrl+d delete,
                     s stop, r start, c clone, ? help

  $ mottainai-cli tui
  $ mottainai-cli -p prod tui tasks running --org acme
  $ mottainai-cli tui --readonly --refresh 10s
`,
		Args: cobra.MaximumNArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			v := config.Viper
			c, err := utils.CreateClient(config)
			fail(err)

			env := &tui.Env{
				Config:   config,
				Client:   c,
				Context:  v.GetString("profile"),
				Server:   v.GetString("master"),
				Profiles: map[string]common.Profile{},
			}
			env.ReadOnly, _ = cmd.Flags().GetBool("readonly")
			env.Org, _ = cmd.Flags().GetString("org")
			var conf common.ProfileConf
			if v.Get("profiles") != nil && v.Unmarshal(&conf) == nil && conf.Profiles != nil {
				env.Profiles = conf.Profiles
			}
			fail(env.LoadUser())

			refresh, _ := cmd.Flags().GetDuration("refresh")
			app := tui.NewApp(env, tui.Options{Refresh: refresh, Command: strings.Join(args, " ")})
			if _, err := tea.NewProgram(app).Run(); err != nil {
				fail(err)
			}
		},
	}
	flags := cmd.Flags()
	flags.Duration("refresh", 5*time.Second, "Auto refresh interval (0 disables it)")
	flags.Bool("readonly", false, "Disable the actions that change the server")
	flags.String("org", "", "Initial scope (organization)")
	return cmd
}

func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err.Error())
		os.Exit(1)
	}
}
