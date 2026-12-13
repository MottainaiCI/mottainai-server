/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package queuesapi

import (
	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
)

// Register registers the routes of the module.
func Register(h *api.Handler) {
	m := h.Core
	reqSignIn := context.Toggle(&context.ToggleOptions{SignInRequired: true})
	reqManager := context.Toggle(&context.ToggleOptions{ManagerRequired: true})
	// Routes callable also by the agents: the handlers check that
	// the users are managers and validate the agent requests.
	reqSignInOrAgent := context.Toggle(&context.ToggleOptions{
		SignInRequired: true,
		AgentAllowed:   true,
	})

	g := m.App

	// NodeQueue actions
	v1.Schema.GetNodeQueueRoute("show_all").ToEcho(g, context.DB(ShowAll), reqSignIn, reqManager)
	v1.Schema.GetNodeQueueRoute("show").ToEcho(g, context.DB(Show), reqSignInOrAgent)
	v1.Schema.GetNodeQueueRoute("show_byagent").ToEcho(g,
		context.FormE(func(q NodeQueue, c *context.Context, db *database.Database) error {
			// The node id is in the path too.
			if q.NodeId == "" {
				q.NodeId = c.Param("nodeid")
			}
			return ShowNode(q, c, db)
		}), reqSignIn, reqManager)
	v1.Schema.GetNodeQueueRoute("create").ToEcho(g, context.FormE(APICreate), reqSignIn, reqManager)
	v1.Schema.GetNodeQueueRoute("add_task").ToEcho(g, context.FormE(AddTask), reqSignInOrAgent)
	v1.Schema.GetNodeQueueRoute("del_task").ToEcho(g, context.FormE(DelTask), reqSignInOrAgent)
	v1.Schema.GetNodeQueueRoute("delete").ToEcho(g, context.FormE(Remove), reqSignIn, reqManager)
	v1.Schema.GetNodeQueueRoute("delete_byid").ToEcho(g, context.DBE(RemoveById), reqSignIn, reqManager)

	// Queue actions
	v1.Schema.GetQueueRoute("show_all").ToEcho(g, context.Form(ShowAllQueues), reqSignIn, reqManager)
	v1.Schema.GetQueueRoute("get_qid").ToEcho(g, context.DBE(GetQid), reqSignInOrAgent)
	v1.Schema.GetQueueRoute("create").ToEcho(g, context.DBE(APIQueueCreate), reqSignIn, reqManager)
	v1.Schema.GetQueueRoute("delete").ToEcho(g, context.DBE(RemoveQueue), reqSignIn, reqManager)
	v1.Schema.GetQueueRoute("add_task_in_progress").ToEcho(g, context.DBE(AddTaskInProgress), reqSignInOrAgent)
	v1.Schema.GetQueueRoute("del_task_in_progress").ToEcho(g, context.DBE(DelTaskInProgress), reqSignInOrAgent)
	v1.Schema.GetQueueRoute("add_task").ToEcho(g, context.DBE(AddTaskInWaiting), reqSignIn, reqManager)
	v1.Schema.GetQueueRoute("del_task").ToEcho(g, context.DBE(DelTaskInWaiting), reqSignInOrAgent)
	v1.Schema.GetQueueRoute("reset").ToEcho(g, context.DBE(ResetQueue), reqSignIn, reqManager)
	// Pipeline API
	v1.Schema.GetQueueRoute("add_pipeline_in_progress").ToEcho(g, context.DBE(AddPipelineInProgress), reqSignIn, reqManager)
	v1.Schema.GetQueueRoute("del_pipeline_in_progress").ToEcho(g, context.DBE(DelPipelineInProgress), reqSignIn, reqManager)
	v1.Schema.GetQueueRoute("add_pipeline").ToEcho(g, context.DBE(AddPipelineInWaiting), reqSignIn, reqManager)
	v1.Schema.GetQueueRoute("del_pipeline").ToEcho(g, context.DBE(DelPipelineInWaiting), reqSignIn, reqManager)
}
