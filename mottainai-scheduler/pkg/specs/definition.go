/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package specs

import (
	"github.com/MottainaiCI/mottainai-server/pkg/queues"
)

type TaskScheduler interface {
	Setup() error
	RetrieveDefaultQueue() error
	RetrieveNodes() error
	GetQueues() ([]queues.Queue, error)
	GetTasks2Inject() (map[string]map[string][]string, error)
	AnalyzePipeline(string, queues.Queue, []queues.Queue) error

	Schedule() error
}

type NodeSlots struct {
	Key           string
	AvailableSlot int
}

type NodeSlotsList []NodeSlots

func (p NodeSlotsList) Len() int           { return len(p) }
func (p NodeSlotsList) Less(i, j int) bool { return p[i].AvailableSlot < p[j].AvailableSlot }
func (p NodeSlotsList) Swap(i, j int)      { p[i], p[j] = p[j], p[i] }
