/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package org

import (
	"fmt"
	"sort"
	"strings"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	audit "github.com/MottainaiCI/mottainai-server/pkg/audit"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	cobra "github.com/spf13/cobra"
)

// auditFilters are the flags of the audit trail mapped to the query
// parameters of the API.
var auditFilters = []struct{ flag, param, help string }{
	{"user-id", "user_id", "Events of the user (name or id)"},
	{"action", "action", "Action (e.g. launcher.run, repository.run)"},
	{"source", "source", "Source of the event (e.g. api, agent)"},
	{"resource", "resource", "Kind of the resource"},
	{"resource-id", "resource_id", "Id (or name) of the resource"},
	{"task-id", "task_id", "Events of the task"},
}

type auditPage struct {
	Items    []audit.Event `json:"items"`
	Total    int           `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"page_size"`
}

// runAudit prints a page of the trail (org empty: the global trail).
func runAudit(config *setting.Config, cmd *cobra.Command, org string) {
	p := PageFromFlags(cmd)
	p.Filters = map[string]string{}
	for _, f := range auditFilters {
		p.Filters[f.param], _ = cmd.Flags().GetString(f.flag)
	}
	var page auditPage
	Fail(client.AuditList(newClient(config), org, p, &page))
	if isJSON(cmd) {
		PrintJSON(page)
		return
	}
	table := ui.NewTable("Time", "Source", "Action", "Who", "Organization", "Resource", "Status", "Details")
	table.ColorStatus = false
	for _, e := range page.Items {
		who := e.UserName
		if who == "" {
			who = e.UserID
		}
		if e.AgentNode != "" {
			who = strings.TrimSpace(who + " agent:" + e.AgentNode)
		}
		if e.TaskID != "" {
			who = strings.TrimSpace(who + " task:" + e.TaskID)
		}
		res := e.Resource
		if e.ResourceID != "" {
			res += "/" + e.ResourceID
		}
		status := ""
		if e.Status != 0 {
			status = fmt.Sprintf("%d", e.Status)
		}
		details := []string{}
		for k, v := range e.Details {
			details = append(details, k+"="+v)
		}
		sort.Strings(details)
		table.Append(e.Time, e.Source, e.Action, who, e.Organization, res, status, strings.Join(details, " "))
	}
	table.Render()
	PrintPageFooter(page.Page, len(page.Items), page.Total)
}

func addAuditFlags(cmd *cobra.Command) {
	for _, f := range auditFilters {
		cmd.Flags().String(f.flag, "", f.help)
	}
	AddPageFlags(cmd)
	cmd.Flags().Lookup("search").Usage = "Substring searched in the event"
	cmd.Flags().Bool("json", false, "JSON output")
}

func newAuditCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "audit <org> [filters]",
		Short: "Audit trail of the organization (managers), newest first",
		Long: `Audit trail of the organization (managers only), newest first.

  $ mottainai-cli org audit acme --action launcher.run
  $ mottainai-cli org audit acme --user-id <id> --page 2
`,
		Args: cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			runAudit(config, cmd, args[0])
		},
	}
	addAuditFlags(cmd)
	return cmd
}

// NewAuditCommand returns the command "audit": the global trail (the
// superadmins see all the events, the other users their operations).
func NewAuditCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "audit [filters]",
		Short: "Audit trail (superadmins all the events, the other users their operations)",
		Long: `Audit trail of the platform, newest first: the superadmins see all the
events, the other users only their operations. The trail of an
organization is shown by ` + "`mottainai-cli org audit <org>`" + `.

  $ mottainai-cli audit --action repository.run
  $ mottainai-cli audit --task-id <task> --json
`,
		Args: cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			runAudit(config, cmd, "")
		},
	}
	addAuditFlags(cmd)
	return cmd
}
