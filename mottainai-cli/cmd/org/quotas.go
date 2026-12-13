/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package org

import (
	"fmt"
	"strconv"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	cobra "github.com/spf13/cobra"
)

// PrintQuotas prints the usage of the quotas.
func PrintQuotas(list []client.QuotaUsage) {
	table := ui.NewTable("Kind", "Area", "Path", "Limit", "Used", "Available", "Provider")
	for _, u := range list {
		limit, avail := "-", "-"
		if u.LimitBytes > 0 {
			limit = strconv.FormatInt(u.LimitBytes, 10)
			avail = strconv.FormatInt(u.AvailableBytes, 10)
		}
		table.Append(u.Kind, u.Area, u.Path, limit,
			strconv.FormatInt(u.UsedBytes, 10), avail, u.Provider)
	}
	table.Render()
}

func newQuotasCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:     "quotas [command]",
		Aliases: []string{"quota"},
		Short:   "Quotas of the organization (set by the superadmins)",
	}
	list := &cobra.Command{
		Use:   "list <org>",
		Short: "Quotas of the organization and of its namespaces with the usage",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			l, err := client.OrgQuotaList(newClient(config), args[0])
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(l)
				return
			}
			PrintQuotas(l)
		},
	}
	list.Flags().Bool("json", false, "JSON output")
	set := &cobra.Command{
		Use:   "set <org> <namespaces|storages|artefacts> <limit>",
		Short: "Set the quota of the organization in an area (e.g. 50G)",
		Args:  cobra.ExactArgs(3),
		Run: func(cmd *cobra.Command, args []string) {
			u, err := client.OrgQuotaSet(newClient(config), args[0], args[1], args[2])
			Fail(err)
			PrintQuotas([]client.QuotaUsage{*u})
		},
	}
	del := &cobra.Command{
		Use:   "delete <org> <namespaces|storages|artefacts>",
		Short: "Remove the quota of the organization in an area",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			Fail(client.OrgQuotaDelete(newClient(config), args[0], args[1]))
			fmt.Println("Quota removed.")
		},
	}
	cmd.AddCommand(list, set, del)
	return cmd
}
