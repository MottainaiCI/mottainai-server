/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package nodesapi

import (
	"github.com/MottainaiCI/mottainai-server/pkg/context"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
)

func Remove(ctx *context.Context, db *database.Database) error {

	id := ctx.Param("id")
	node, err := db.Driver.GetNode(id)
	if err != nil {
		return err // Do not treat it as an error, we have no node with such id.
	}
	if !ctx.CanManageOrg(node.OrgID) {
		ctx.NoPermission()
		return nil
	}

	// Drop the node queue of the node.
	nq, err := db.Driver.GetNodeQueuesByKey(node.TokenID, node.NodeID)
	if err == nil && nq.ID != "" {
		if err := db.Driver.DeleteNodeQueues(nq.ID); err != nil {
			return err
		}
	}

	err = db.Driver.DeleteNode(id)
	if err != nil {
		return err
	}

	ctx.APIActionSuccess()
	return nil
}
