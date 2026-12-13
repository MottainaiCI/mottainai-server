/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package org

import (
	"fmt"
	"strconv"
	"strings"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	cobra "github.com/spf13/cobra"
)

func queuesString(q queues.SchedulerQueues) string {
	ans := "all"
	if len(q.Queues) > 0 {
		ans = strings.Join(q.Queues, ",")
	}
	if len(q.Excluded) > 0 {
		ans += " -" + strings.Join(q.Excluded, ",-")
	}
	return ans
}

func newSchedulersCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:     "schedulers [command] [OPTIONS]",
		Aliases: []string{"scheduler"},
		Short:   "Manage the schedulers of an organization (managers)",
		Long: `Show the schedulers registered by the organization and the queues that
they monitor. The managers remap at runtime the queues of a scheduler:
the scheduler applies them at the next heartbeat.`,
	}

	list := &cobra.Command{
		Use:   "list <org>",
		Short: "List the schedulers with the queues monitored",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			l, err := client.OrgSchedulerList(newClient(config), args[0])
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(l)
				return
			}
			table := ui.NewTable("ID", "Host", "Alive", "Last seen", "Queues", "Override", "Monitored", "Agents")
			for _, s := range l {
				table.Append(s.ID, s.Hostname, strconv.FormatBool(s.Alive), s.LastSeen,
					queuesString(s.Effective), strconv.FormatBool(s.Override != nil),
					strings.Join(s.Monitored, ","), strconv.Itoa(s.Agents))
			}
			table.Render()
		},
	}
	list.Flags().Bool("json", false, "JSON output")

	show := &cobra.Command{
		Use:   "show <org> <scheduler-id>",
		Short: "Show a scheduler",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			s, err := client.OrgSchedulerShow(newClient(config), args[0], args[1])
			Fail(err)
			PrintJSON(s)
		},
	}

	set := &cobra.Command{
		Use:   "queues <org> <scheduler-id> [--queue <name>]... [--exclude <name>]...",
		Short: "Remap the queues monitored by the scheduler (no queues: all the queues)",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			q, _ := cmd.Flags().GetStringSlice("queue")
			ex, _ := cmd.Flags().GetStringSlice("exclude")
			s, err := client.OrgSchedulerSetQueues(newClient(config), args[0], args[1],
				&queues.SchedulerQueues{Queues: q, Excluded: ex})
			Fail(err)
			fmt.Printf("Scheduler %s: queues %s (applied at the next heartbeat).\n", s.ID, queuesString(s.Effective))
		},
	}
	set.Flags().StringSlice("queue", []string{}, "Queue to monitor (repeatable)")
	set.Flags().StringSlice("exclude", []string{}, "Queue to exclude (repeatable)")

	reset := &cobra.Command{
		Use:   "reset <org> <scheduler-id>",
		Short: "Restore the queues of the configuration of the scheduler",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			s, err := client.OrgSchedulerSetQueues(newClient(config), args[0], args[1], nil)
			Fail(err)
			fmt.Printf("Scheduler %s: queues %s.\n", s.ID, queuesString(s.Effective))
		},
	}

	del := &cobra.Command{
		Use:   "delete <org> <scheduler-id>",
		Short: "Remove the registration of a scheduler",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			Fail(client.OrgSchedulerDelete(newClient(config), args[0], args[1]))
			fmt.Printf("Scheduler %s removed.\n", args[1])
		},
	}

	cmd.AddCommand(list, show, set, reset, del)
	return cmd
}
