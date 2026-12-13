/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package org

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	cobra "github.com/spf13/cobra"
)

// ParseQueuesSpec converts the --queue name=N flags in the queues spec.
func ParseQueuesSpec(queues []string, concurrency int) (*client.QueuesSpec, error) {
	if len(queues) == 0 {
		return nil, fmt.Errorf("at least one --queue <name>=<max tasks> is required")
	}
	if concurrency < 0 {
		return nil, fmt.Errorf("invalid concurrency %d", concurrency)
	}
	spec := &client.QueuesSpec{Queues: map[string]int{}, Concurrency: concurrency}
	for _, q := range queues {
		idx := strings.LastIndex(q, "=")
		if idx <= 0 || idx == len(q)-1 {
			return nil, fmt.Errorf("invalid queue %q: use <name>=<max tasks>", q)
		}
		name := strings.TrimSpace(q[:idx])
		n, err := strconv.Atoi(strings.TrimSpace(q[idx+1:]))
		if err != nil || n < 0 || name == "" {
			return nil, fmt.Errorf("invalid queue %q: use <name>=<max tasks>", q)
		}
		spec.Queues[name] = n
	}
	return spec, nil
}

func formatQueues(q map[string]int) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	ans := []string{}
	for _, k := range keys {
		ans = append(ans, fmt.Sprintf("%s=%d", k, q[k]))
	}
	return strings.Join(ans, ",")
}

func overrideString(q *nodes.QueuesConfig) string {
	if q == nil {
		return "-"
	}
	return fmt.Sprintf("%s (concurrency %d)", formatQueues(q.Queues), q.Concurrency)
}

func addQueuesFlags(cmd *cobra.Command) {
	cmd.Flags().StringArrayP("queue", "q", []string{},
		"Queue with the max number of tasks: <name>=<max tasks> (repeatable)")
	cmd.Flags().IntP("concurrency", "c", 0, "Max number of tasks executed at the same time")
	cmd.Flags().Bool("json", false, "JSON output")
}

func queuesSpecFromFlags(cmd *cobra.Command) *client.QueuesSpec {
	queues, _ := cmd.Flags().GetStringArray("queue")
	concurrency, _ := cmd.Flags().GetInt("concurrency")
	spec, err := ParseQueuesSpec(queues, concurrency)
	Fail(err)
	return spec
}

// ---------------------------------------------------------------------
// Agent tokens
// ---------------------------------------------------------------------

func newAgentTokenCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:     "agent-token [command] [OPTIONS]",
		Aliases: []string{"agent-tokens", "at"},
		Short:   "Manage the agent tokens of an organization (owners and admins)",
		Long: `Manage the agent tokens of an organization (owners and admins).

The agents authenticate with an agent token (agent.token in the agent
configuration or the env variable MOTTAINAI_AGENT__TOKEN) and they run
only the tasks of the projects of the organization.

  $ mottainai-cli org agent-token create acme builders --expires 90d
  $ mottainai-cli org agent-token queues set acme <id> --queue docker_amd64=2 --concurrency 2
  $ mottainai-cli org agent-token projects set acme <id> web ci
  $ mottainai-cli org agent-token revoke acme <id>
`,
	}
	cmd.AddCommand(
		newAgentTokenListCommand(config),
		newAgentTokenCreateCommand(config),
		newAgentTokenShowCommand(config),
		newAgentTokenRevokeCommand(config),
		newAgentTokenRenewCommand(config),
		newAgentTokenDeleteCommand(config),
		newAgentTokenQueuesCommand(config),
		newAgentTokenProjectsCommand(config),
	)
	return cmd
}

// projectNames converts the ids of the projects of the organization in
// names (the ids not found are kept).
func projectNames(c client.HttpClient, org string, ids []string) string {
	if ids == nil {
		return "all"
	}
	names := map[string]string{}
	if list, err := client.ProjectList(c, org); err == nil {
		for _, p := range list {
			names[p.ID] = p.Name
		}
	}
	ans := make([]string, 0, len(ids))
	for _, id := range ids {
		if n, ok := names[id]; ok {
			ans = append(ans, n)
		} else {
			ans = append(ans, id)
		}
	}
	return strings.Join(ans, ",")
}

func tokenProjects(t *nodes.AgentToken) []string {
	if t.ProjectsOverride == nil {
		return nil
	}
	return t.ProjectsOverride.Projects
}

func newAgentTokenProjectsCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "projects [command]",
		Short: "Restrict the nodes of the token to the tasks of some projects",
		Long: `Restrict the nodes of the token to the tasks of some projects of the
organization (default: all the projects). The scheduler assigns to the
nodes of the token only the tasks of these projects and the server
rejects the other ones.`,
	}
	set := &cobra.Command{
		Use:   "set <org> <token-id> <project>...",
		Short: "Set the projects of the token",
		Args:  cobra.MinimumNArgs(3),
		Run: func(cmd *cobra.Command, args []string) {
			c := newClient(config)
			t, err := client.AgentTokenSetProjects(c, args[0], args[1], args[2:])
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(t)
				return
			}
			fmt.Printf("Projects of the agent token %s: %s\n", args[1], projectNames(c, args[0], tokenProjects(t)))
		},
	}
	set.Flags().Bool("json", false, "JSON output")
	clear := &cobra.Command{
		Use:   "clear <org> <token-id>",
		Short: "Remove the projects override (all the projects)",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			t, err := client.AgentTokenSetProjects(newClient(config), args[0], args[1], nil)
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(t)
				return
			}
			fmt.Printf("Projects override of the agent token %s removed: all the projects.\n", args[1])
		},
	}
	clear.Flags().Bool("json", false, "JSON output")
	cmd.AddCommand(set, clear)
	return cmd
}

func printAgentToken(t *nodes.AgentToken) {
	fmt.Printf("Agent token:  %s\nID:           %s\n", t.Name, t.ID)
	if t.Description != "" {
		fmt.Printf("Description:  %s\n", t.Description)
	}
	fmt.Printf("Created:      %s (by %s)\n", t.CreatedTime, t.CreatedBy)
	expires := t.ExpiresAt
	if expires == "" {
		expires = "never"
	}
	fmt.Printf("Expires:      %s\nRevoked:      %v\n", expires, t.Revoked)
	if t.LastUsed != "" {
		fmt.Printf("Last used:    %s\n", t.LastUsed)
	}
	fmt.Printf("Queues:       %s\n", overrideString(t.QueuesOverride))
}

func newAgentTokenListCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "list <org>",
		Short: "List the agent tokens of the organization",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			list, err := client.AgentTokenList(newClient(config), args[0])
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(list)
				return
			}
			c := newClient(config)
			table := ui.NewTable("ID", "Name", "Expires", "Revoked", "Last used", "Queues override", "Projects")
			// "Revoked" true would be colored as a success value.
			table.ColorStatus = false
			for i, t := range list {
				table.Append(t.ID, t.Name, t.ExpiresAt,
					strconv.FormatBool(t.Revoked), t.LastUsed, overrideString(t.QueuesOverride),
					projectNames(c, args[0], tokenProjects(&list[i])))
			}
			table.Render()
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newAgentTokenCreateCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "create <org> <name> [--description <text>] [--expires <duration|RFC3339>]",
		Short: "Create an agent token (the token is printed only now)",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			desc, _ := cmd.Flags().GetString("description")
			expires, _ := cmd.Flags().GetString("expires")
			t, err := client.AgentTokenCreate(newClient(config), args[0], client.AgentTokenSpec{
				Name: args[1], Description: desc, Expires: expires,
			})
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(t)
				return
			}
			printAgentToken(&t.AgentToken)
			fmt.Printf("\nToken: %s\n\n", t.Token)
			fmt.Println("Store the token now: it isn't visible anymore. Configure it in the")
			fmt.Println("agent as agent.token (or agent.token_file, or MOTTAINAI_AGENT__TOKEN).")
		},
	}
	cmd.Flags().StringP("description", "d", "", "Description of the token")
	cmd.Flags().StringP("expires", "e", "", "Expiration: a duration (720h, 90d) or a RFC3339 date")
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newAgentTokenShowCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "show <org> <token-id>",
		Short: "Show an agent token",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			t, err := client.AgentTokenShow(newClient(config), args[0], args[1])
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(t)
				return
			}
			printAgentToken(t)
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newAgentTokenRevokeCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "revoke <org> <token-id>",
		Short: "Revoke an agent token: its agents are rejected",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			t, err := client.AgentTokenRevoke(newClient(config), args[0], args[1])
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(t)
				return
			}
			fmt.Printf("Agent token %s revoked.\n", args[1])
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newAgentTokenRenewCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "renew <org> <token-id> --expires <duration|RFC3339|never>",
		Short: "Change the validity of an agent token (also an expired one)",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			expires, _ := cmd.Flags().GetString("expires")
			t, err := client.AgentTokenSetExpiration(newClient(config), args[0], args[1], expires)
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(t)
				return
			}
			printAgentToken(t)
		},
	}
	cmd.Flags().StringP("expires", "e", "", "Validity: a duration (720h, 90d), a RFC3339 date or never")
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newAgentTokenDeleteCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "delete <org> <token-id>",
		Short: "Delete an agent token and its nodes",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			Fail(client.AgentTokenDelete(newClient(config), args[0], args[1]))
			if isJSON(cmd) {
				PrintJSON(map[string]string{"status": "ok"})
				return
			}
			fmt.Printf("Agent token %s deleted.\n", args[1])
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newAgentTokenQueuesCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "queues [command]",
		Short: "Override the queues of all the nodes of the token",
		Long: `Override the queues of all the nodes of the token. The override of a
node wins over the override of the token that wins over the agent
configuration. The agents apply the change on the next keepalive.`,
	}
	set := &cobra.Command{
		Use:   "set <org> <token-id> --queue <name>=<max tasks> [--concurrency N]",
		Short: "Set the queues override of the token",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			spec := queuesSpecFromFlags(cmd)
			t, err := client.AgentTokenSetQueues(newClient(config), args[0], args[1], spec)
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(t)
				return
			}
			fmt.Printf("Queues of the agent token %s: %s\n", args[1], overrideString(t.QueuesOverride))
		},
	}
	addQueuesFlags(set)
	clear := &cobra.Command{
		Use:   "clear <org> <token-id>",
		Short: "Remove the queues override of the token",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			t, err := client.AgentTokenSetQueues(newClient(config), args[0], args[1], nil)
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(t)
				return
			}
			fmt.Printf("Queues override of the agent token %s removed.\n", args[1])
		},
	}
	clear.Flags().Bool("json", false, "JSON output")
	cmd.AddCommand(set, clear)
	return cmd
}

// ---------------------------------------------------------------------
// Nodes
// ---------------------------------------------------------------------

func newNodesCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:     "nodes [command] [OPTIONS]",
		Aliases: []string{"node"},
		Short:   "Manage the nodes (agents) of an organization",
		Long: `Manage the nodes (agents) of an organization. The members can list
them, the owners and admins can delete them and override their queues.

  $ mottainai-cli org nodes list acme
  $ mottainai-cli org nodes queues set acme <node-id> --queue lxd=1 --concurrency 1
  $ mottainai-cli org nodes remotes acme --name builder1
`,
	}
	cmd.AddCommand(
		newNodesListCommand(config),
		newNodesShowCommand(config),
		newNodesDeleteCommand(config),
		newNodesQueuesCommand(config),
		newRemotesCommand(config),
	)
	return cmd
}

func printNode(n *nodes.Node) {
	fmt.Printf("Node:          %s\nHostname:      %s\nNode ID:       %s\n", n.ID, n.Hostname, n.NodeID)
	fmt.Printf("Agent token:   %s\nLast report:   %s\nStandalone:    %v\n", n.TokenID, n.LastReport, n.Standalone)
	if len(n.Executors) > 0 {
		fmt.Printf("Executors:     %s\n", strings.Join(n.Executors, ","))
	}
	fmt.Printf("Queues:        %s (concurrency %d, from %s)\n", formatQueues(n.Queues), n.Concurrency, n.QueuesSource)
	fmt.Printf("Agent queues:  %s (concurrency %d)\n", formatQueues(n.AgentQueues), n.AgentConcurrency)
	fmt.Printf("Node override: %s\n", overrideString(n.QueuesOverride))
}

func newNodesListCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "list <org>",
		Short: "List the nodes of the organization",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			list, err := client.OrgNodeList(newClient(config), args[0])
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(list)
				return
			}
			table := ui.NewTable("ID", "Hostname", "Token", "Queues", "Concurrency", "Source", "Last report")
			for _, n := range list {
				table.Append(n.ID, n.Hostname, n.TokenID, formatQueues(n.Queues),
					strconv.Itoa(n.Concurrency), n.QueuesSource, n.LastReport)
			}
			table.Render()
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newNodesShowCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "show <org> <node-id>",
		Short: "Show a node of the organization",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			n, err := client.OrgNodeShow(newClient(config), args[0], args[1])
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(n)
				return
			}
			printNode(n)
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newNodesDeleteCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "delete <org> <node-id>",
		Short: "Delete a node (a running agent registers again)",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			Fail(client.OrgNodeDelete(newClient(config), args[0], args[1]))
			if isJSON(cmd) {
				PrintJSON(map[string]string{"status": "ok"})
				return
			}
			fmt.Printf("Node %s deleted.\n", args[1])
		},
	}
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func newNodesQueuesCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "queues [command]",
		Short: "Override the queues of a node",
		Long: `Override the queues of a node: it wins over the override of the
token and over the agent configuration. The agent applies the change on
the next keepalive.`,
	}
	set := &cobra.Command{
		Use:   "set <org> <node-id> --queue <name>=<max tasks> [--concurrency N]",
		Short: "Set the queues override of the node",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			spec := queuesSpecFromFlags(cmd)
			n, err := client.OrgNodeSetQueues(newClient(config), args[0], args[1], spec)
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(n)
				return
			}
			printNode(n)
		},
	}
	addQueuesFlags(set)
	clear := &cobra.Command{
		Use:   "clear <org> <node-id>",
		Short: "Remove the queues override of the node",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			n, err := client.OrgNodeSetQueues(newClient(config), args[0], args[1], nil)
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(n)
				return
			}
			printNode(n)
		},
	}
	clear.Flags().Bool("json", false, "JSON output")
	cmd.AddCommand(set, clear)
	return cmd
}
