/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package nodesapi

import (
	database "github.com/MottainaiCI/mottainai-server/pkg/db"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
)

// Show returns the node if the caller manages its organization.
func Show(ctx *context.Context, db *database.Database) {

	id := ctx.Param("id")
	node, err := db.Driver.GetNode(id)
	if err != nil || node.ID == "" {
		ctx.NotFound()
		return
	}
	if !ctx.CanManageOrg(node.OrgID) {
		ctx.NoPermission()
		return
	}
	ctx.JSON(200, node)

}

// SelfTasks returns the tasks assigned to the node of the calling agent.
func SelfTasks(ctx *context.Context, db *database.Database) {
	if !ctx.IsAgent() {
		ctx.NoPermission()
		return
	}
	if !ctx.CheckAgentNode() {
		return
	}

	tasks, err := db.Driver.AllNodeTask(db.Config, ctx.Agent.Node.ID)
	if err != nil {
		ctx.NotFound()
		return
	}
	ctx.JSON(200, tasks)
}

// ShowAll returns the nodes of the organizations managed by the caller
// (all for the superadmins).
func ShowAll(ctx *context.Context, db *database.Database) {
	all := db.Driver.AllNodes()
	managed := ctx.ManagedOrgIDs()
	if managed == nil {
		ctx.JSON(200, all)
		return
	}
	ans := all[:0]
	for _, n := range all {
		if managed[n.OrgID] {
			ans = append(ans, n)
		}
	}
	ctx.JSON(200, ans)
}
