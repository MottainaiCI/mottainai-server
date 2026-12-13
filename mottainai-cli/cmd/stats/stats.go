/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package stats

import (
	"encoding/json"
	"fmt"
	"os"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	stats "github.com/MottainaiCI/mottainai-server/pkg/stats"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	cobra "github.com/spf13/cobra"
)

func NewStatsCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "stats [command] [OPTIONS]",
		Short: "Show tasks statistics",
	}
	cmd.AddCommand(newDailyCommand(config))
	return cmd
}

func newDailyCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "daily [--from YYYY-MM-DD] [--to YYYY-MM-DD]",
		Short: "Show the daily task statistics (default last 30 days)",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			fetcher, err := utils.CreateClient(config)
			if err != nil {
				fmt.Println(err.Error())
				os.Exit(1)
			}
			from, _ := cmd.Flags().GetString("from")
			to, _ := cmd.Flags().GetString("to")
			jsonOutput, _ := cmd.Flags().GetBool("json")

			var summary stats.Summary
			tools.CheckError(fetcher.StatsDaily(from, to, &summary))

			if jsonOutput {
				data, _ := json.MarshalIndent(summary, "", "  ")
				fmt.Println(string(data))
				return
			}

			table := ui.NewTable("Day", "Created", "Completed", "Success",
				"Failed", "Error", "Stopped", "Avg duration (s)", "Avg wait (s)")
			for _, d := range summary.Days {
				table.Append(d.Day,
					fmt.Sprint(d.Created), fmt.Sprint(d.Completed), fmt.Sprint(d.Succeeded),
					fmt.Sprint(d.Failed), fmt.Sprint(d.Errored), fmt.Sprint(d.Stopped),
					fmt.Sprintf("%.0f", d.AvgDurationSec), fmt.Sprintf("%.0f", d.AvgWaitSec),
				)
			}
			table.SetFooter("Total", fmt.Sprint(summary.Created),
				fmt.Sprint(summary.Completed), fmt.Sprint(summary.Succeeded),
				fmt.Sprint(summary.Failed), fmt.Sprint(summary.Errored),
				fmt.Sprint(summary.Stopped), "", "")
			table.Render()
		},
	}
	var flags = cmd.Flags()
	flags.String("from", "", "First day (YYYY-MM-DD)")
	flags.String("to", "", "Last day (YYYY-MM-DD)")
	flags.Bool("json", false, "JSON output")
	return cmd
}
