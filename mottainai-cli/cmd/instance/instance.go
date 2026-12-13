/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package instance contains the commands of the history of the server
// instances (superadmin).
package instance

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	ui "github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
	yaml "sigs.k8s.io/yaml"
)

// NewInstanceCommand returns the command "instance".
func NewInstanceCommand(config *setting.Config) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "instance [command] [OPTIONS]",
		Aliases: []string{"instances", "inst"},
		Short:   "Show the history of the server instances (superadmin)",
	}

	var f client.InstanceFilter
	list := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls", "get"},
		Short:   "List the server instances, newest first",
		Args:    cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			c := newClient(config)
			l, err := client.InstanceList(c, f)
			fail(err)
			if out, _ := cmd.Flags().GetString("output"); out != "" && out != "wide" {
				print(out, l)
				return
			}
			wide, _ := cmd.Flags().GetString("output")
			headers := []string{"ID", "Hostname", "Services", "Status", "Version", "PID", "Restarts", "Started", "Last seen"}
			if wide == "wide" {
				headers = append(headers, "URL", "Listen", "Commit", "First start", "ID file")
			}
			table := ui.NewTable(headers...)
			for _, i := range l {
				row := []string{i.ID, i.Hostname, strings.Join(i.Services, ","), i.Status, i.Version, strconv.Itoa(i.PID), strconv.Itoa(i.Restarts),
					ui.Age(i.StartedTime), ui.Age(i.LastSeen)}
				if wide == "wide" {
					row = append(row, i.URL, i.Listen, i.Commit, ui.Age(i.FirstStartedTime), i.IDFile)
				}
				table.Append(row...)
			}
			table.Render()
		},
	}
	list.Flags().StringVar(&f.Hostname, "hostname", "", "Filter by hostname")
	list.Flags().StringVar(&f.Service, "service", "", "Filter by service exposed (api, files, webhook)")
	list.Flags().StringVar(&f.Status, "status", "", "Filter by status (running, stopped, unreachable)")
	list.Flags().StringP("output", "o", "", "Output format: wide, json, yaml")

	show := &cobra.Command{
		Use:     "show <id>",
		Aliases: []string{"describe"},
		Short:   "Show a server instance with its configuration",
		Args:    cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			i, err := client.InstanceShow(newClient(config), args[0])
			fail(err)
			out, _ := cmd.Flags().GetString("output")
			print(out, i)
		},
	}
	show.Flags().StringP("output", "o", "yaml", "Output format: json, yaml")

	del := &cobra.Command{
		Use:     "delete <id>...",
		Aliases: []string{"rm", "remove"},
		Short:   "Remove server instances from the history (not the alive ones)",
		Args:    cobra.MinimumNArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			c := newClient(config)
			code := 0
			for _, id := range args {
				if err := client.InstanceDelete(c, id); err != nil {
					fmt.Fprintf(os.Stderr, "Error: %s: %s\n", id, err.Error())
					code = 1
					continue
				}
				fmt.Printf("instance %s deleted\n", id)
			}
			os.Exit(code)
		},
	}

	cmd.AddCommand(list, show, del)
	return cmd
}

func newClient(config *setting.Config) client.HttpClient {
	c, err := utils.CreateClient(config)
	fail(err)
	return c
}

func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err.Error())
		os.Exit(1)
	}
}

func print(format string, v interface{}) {
	data, err := json.MarshalIndent(v, "", "  ")
	fail(err)
	if format == "json" {
		fmt.Println(string(data))
		return
	}
	y, err := yaml.JSONToYAML(data)
	fail(err)
	fmt.Print(string(y))
}
