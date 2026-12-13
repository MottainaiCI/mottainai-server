/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package stats is the API of the statistics of the tasks. The
// statistics are split by scope:
//
//   - user: the tasks of the signed in user (every user);
//   - org: the tasks of the projects of an organization (managers of
//     the organization);
//   - platform: all the tasks, also split by organization (superadmin).
package stats

import (
	"net/http"
	"sort"
	"time"

	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	common "github.com/MottainaiCI/mottainai-server/pkg/api/v1/common"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	stats "github.com/MottainaiCI/mottainai-server/pkg/stats"
	agenttasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	echo "github.com/labstack/echo/v5"
)

const maxDailyRange = 366

// Register registers the routes of the statistics.
func Register(h *api.Handler) {
	g := h.Group()
	r := v1.Schema.GetStatsRoute

	r("info").ToEcho(g, UserInfo(h), common.SignIn)
	r("daily").ToEcho(g, UserDaily(h), common.SignIn)
	r("dashboard").ToEcho(g, UserInfo(h), common.SignIn)
	r("org_info").ToEcho(g, OrgInfo(h), common.SignIn)
	r("org_daily").ToEcho(g, OrgDaily(h), common.SignIn)
	r("platform").ToEcho(g, PlatformDaily(h), common.SignIn, common.Admin)
	r("platform_orgs").ToEcho(g, PlatformOrgs(h), common.SignIn, common.Admin)
	r("daily_refresh").ToEcho(g, Refresh(h), common.SignIn, common.Admin)
}

// Info is the status of the tasks of a scope.
type Info struct {
	Scope     string         `json:"scope"`
	ScopeID   string         `json:"scope_id,omitempty"`
	Total     int            `json:"total"`
	ByStatus  map[string]int `json:"by_status"`
	ByResult  map[string]int `json:"by_result"`
	ByQueue   map[string]int `json:"by_queue"`
	ByProject map[string]int `json:"by_project"`
}

func newInfo(scope, id string, list []agenttasks.Task) *Info {
	ans := &Info{Scope: scope, ScopeID: id, Total: len(list),
		ByStatus: map[string]int{}, ByResult: map[string]int{},
		ByQueue: map[string]int{}, ByProject: map[string]int{}}
	for _, t := range list {
		ans.ByStatus[t.Status]++
		if t.Status == setting.TASK_STATE_DONE {
			ans.ByResult[t.Result]++
		}
		ans.ByQueue[t.Queue]++
		if t.ProjectID != "" {
			ans.ByProject[t.ProjectID]++
		}
	}
	return ans
}

// dailyRange parses the from/to query params (format 2006-01-02). The
// default range is the last 30 days.
func dailyRange(c *echo.Context) (string, string, error) {
	now := time.Now().UTC()
	to := now
	from := now.AddDate(0, 0, -29)
	if v := c.QueryParam("to"); v != "" {
		t, err := time.Parse(stats.DayLayout, v)
		if err != nil {
			return "", "", err
		}
		to = t
		if c.QueryParam("from") == "" {
			from = to.AddDate(0, 0, -29)
		}
	}
	if v := c.QueryParam("from"); v != "" {
		t, err := time.Parse(stats.DayLayout, v)
		if err != nil {
			return "", "", err
		}
		from = t
	}
	if from.After(to) {
		from, to = to, from
	}
	if to.Sub(from) > maxDailyRange*24*time.Hour {
		from = to.AddDate(0, 0, -maxDailyRange)
	}
	return stats.Day(from), stats.Day(to), nil
}

func daily(h *api.Handler, c *echo.Context, scope, id string) error {
	from, to, err := dailyRange(c)
	if err != nil {
		return common.Error(c, echo.NewHTTPError(http.StatusBadRequest,
			"invalid date, expected YYYY-MM-DD: "+err.Error()))
	}
	days, err := h.DB().Driver.GetTaskStatsDaily(stats.Query{Scope: scope, ScopeID: id, From: from, To: to})
	if err != nil {
		return common.Error(c, err)
	}
	return c.JSON(http.StatusOK, stats.Summarize(from, to, days))
}

// UserInfo returns the status of the tasks of the signed in user.
//
// GET /api/v1/stats
func UserInfo(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		a := common.Actor(c)
		list, err := h.DB().Driver.AllUserTask(h.Config(), a.ID, nil)
		if err != nil {
			return common.Error(c, err)
		}
		return c.JSON(http.StatusOK, newInfo(stats.ScopeUser, a.ID, list))
	}
}

// UserDaily returns the daily statistics of the tasks of the user.
//
// GET /api/v1/stats/daily?from=&to=
func UserDaily(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return daily(h, c, stats.ScopeUser, common.Actor(c).ID)
	}
}

// managedOrg returns the organization if the actor is a manager.
func managedOrg(h *api.Handler, c *echo.Context) (string, error) {
	a := common.Actor(c)
	org, err := h.Manager().GetOrganization(c.Param("org"))
	if err != nil {
		return "", err
	}
	if !a.SysAdmin && !org.IsManager(a.ID) {
		return "", orgmanager.ErrForbidden
	}
	return org.ID, nil
}

// OrgInfo returns the status of the tasks of the projects of the
// organization (managers).
//
// GET /api/v1/orgs/:org/stats
func OrgInfo(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		orgID, err := managedOrg(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		projects, err := h.DB().Driver.GetProjectsByOrg(orgID)
		if err != nil {
			return common.Error(c, err)
		}
		list := []agenttasks.Task{}
		for _, p := range projects {
			l, err := h.DB().Driver.GetTasksByProject(p.ID)
			if err != nil {
				return common.Error(c, err)
			}
			list = append(list, l...)
		}
		return c.JSON(http.StatusOK, newInfo(stats.ScopeOrg, orgID, list))
	}
}

// OrgDaily returns the daily statistics of the organization (managers).
//
// GET /api/v1/orgs/:org/stats/daily?from=&to=
func OrgDaily(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		orgID, err := managedOrg(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		return daily(h, c, stats.ScopeOrg, orgID)
	}
}

// PlatformDaily returns the daily statistics of the whole platform
// (superadmin).
//
// GET /api/v1/stats/platform?from=&to=
func PlatformDaily(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return daily(h, c, stats.ScopePlatform, "")
	}
}

// OrgSummary is the summary of an organization in a range of days.
type OrgSummary struct {
	OrgID   string         `json:"organization_id"`
	OrgName string         `json:"organization"`
	Summary *stats.Summary `json:"summary"`
}

// PlatformOrgs returns the summary of every organization (superadmin).
//
// GET /api/v1/stats/platform/orgs?from=&to=
func PlatformOrgs(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		from, to, err := dailyRange(c)
		if err != nil {
			return common.Error(c, echo.NewHTTPError(http.StatusBadRequest, err.Error()))
		}
		ans := []OrgSummary{}
		for _, o := range h.DB().Driver.AllOrganizations() {
			days, err := h.DB().Driver.GetTaskStatsDaily(stats.Query{
				Scope: stats.ScopeOrg, ScopeID: o.ID, From: from, To: to})
			if err != nil {
				return common.Error(c, err)
			}
			ans = append(ans, OrgSummary{OrgID: o.ID, OrgName: o.Name,
				Summary: stats.Summarize(from, to, days)})
		}
		sort.Slice(ans, func(i, j int) bool { return ans[i].OrgName < ans[j].OrgName })
		return c.JSON(http.StatusOK, ans)
	}
}

// Refresh forces the update of the daily statistics (superadmin).
//
// POST /api/v1/stats/daily/refresh
func Refresh(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		n, err := h.Core.Stats.Collect()
		if err != nil {
			return common.Error(c, err)
		}
		return c.JSON(http.StatusOK, map[string]interface{}{"status": "ok", "days": n})
	}
}
