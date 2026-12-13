/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package scheduler

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	setting "github.com/MottainaiCI/mottainai-server/mottainai-scheduler/pkg/config"
	specs "github.com/MottainaiCI/mottainai-server/mottainai-scheduler/pkg/specs"
	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	"github.com/MottainaiCI/mottainai-server/pkg/queues"
	msetting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

type SimpleTaskScheduler struct {
	*DefaultTaskScheduler
}

func NewSimpleTaskScheduler(config *setting.Config) *SimpleTaskScheduler {
	return &SimpleTaskScheduler{
		DefaultTaskScheduler: NewDefaultTaskScheduler(config),
	}
}

func (s *SimpleTaskScheduler) Schedule() error {
	tasksmap, err := s.GetTasks2Inject()
	if err != nil {
		return err
	}

	if len(tasksmap) > 0 {
		for nodeid, m := range tasksmap {

			akey := s.Agents[nodeid].TokenID
			nid := s.Agents[nodeid].NodeID

			for q, qtasks := range m {
				fields := strings.Split(q, "|")
				// fields[0] contains queue name
				// fields[1] contains queue id
				for _, tid := range qtasks {

					// Ensure that the task is not completed.
					// Retrieving task information.
					tdata, err := s.Fetcher.GetTask(tid)
					if err != nil {
						return errors.New(fmt.Sprintf(
							"Error on retrieve data of the tash task %s to queue %s (%s): %s."+
								" Waiting next cycle.",
							tid,
							fields[0],
							fields[1],
							err.Error()))
					}

					taskCandidate := tasks.NewTaskFromJson(tdata)
					if taskCandidate.Status == msetting.TASK_STATE_DONE ||
						taskCandidate.Status == msetting.TASK_STATE_STOPPED ||
						taskCandidate.Status == msetting.TASK_STATE_ASK_STOP {

						fmt.Println("Task " + tid + " to agent " + nid + " in state " +
							taskCandidate.Status + ". Waiting next cycle.")

						goto end
					}

					// Check if the task is already been assigned to a target node.
					if (taskCandidate.Status == msetting.TASK_STATE_WAIT ||
						taskCandidate.Status == msetting.TASK_STATE_RUNNING) &&
						taskCandidate.Node != "" {
						fmt.Println("Task " + tid + " assigned to agent id " + taskCandidate.Node + " in state " +
							taskCandidate.Status + ". Nothing to do. Waiting next cycle.")

						goto end
					}

					_, err = s.Fetcher.NodeQueueAddTask(akey, nid, fields[0], tid)
					if err != nil {
						return errors.New(fmt.Sprintf(
							"Error on add task %s to queue %s (%s): %s",
							tid,
							fields[0],
							fields[1],
							err.Error()))
					}

					fmt.Println("Assigned task " + tid + " to agent " + nid + ".")

					// Remote task from queue to avoid reinjection
					req := &schema.Request{
						Route: v1.Schema.GetQueueRoute("del_task"),
						Options: map[string]interface{}{
							":qid": fields[1],
							":tid": tid,
						},
					}
					resp, err := s.Fetcher.HandleAPIResponse(req)
					if err != nil {
						return errors.New(fmt.Sprintf(
							"Error on del task %s from queue %s: %s",
							tid, fields[1],
							err.Error()))
					}
					if resp.Status == "ko" {
						return errors.New("Error on delete task " + tid +
							" from queue " + fields[0])
					}
				}
			}
		}
	}
end:

	return nil
}

func (s *SimpleTaskScheduler) GetTasks2Inject() (map[string]map[string][]string, error) {
	ans := make(map[string]map[string][]string, 0)

	allQueues, err := s.GetQueues()
	if err != nil {
		return ans, err
	}

	queuesWithTasks := []queues.Queue{}
	// Identify queues with tasks in waiting
	for _, q := range allQueues {
		if len(q.Waiting) > 0 || len(q.PipelinesInProgress) > 0 {
			queuesWithTasks = append(queuesWithTasks, q)
		}
	}

	if len(queuesWithTasks) == 0 {
		// Nothing to do
		fmt.Println("No tasks or pipeline available. Nothing to do.")
		return ans, nil
	}

	// Retrieve node quests
	nodeQueues, err := s.GetNodeQueues()
	if err != nil {
		return ans, err
	}

	for _, q := range queuesWithTasks {
		if len(q.Waiting) > 0 {
			m, err := s.elaborateQueue(q, nodeQueues)
			if err != nil {
				fmt.Println(fmt.Sprintf("Error on elaborate queue %s: %s",
					q, err.Error()))
				continue
			}

			if len(m) > 0 {
				for idnode, tasks := range m {
					if _, ok := ans[idnode]; !ok {
						ans[idnode] = make(map[string][]string, 0)
					}
					ans[idnode][fmt.Sprintf("%s|%s", q.Name, q.Qid)] = tasks
				}
			} else {
				fmt.Println(fmt.Sprintf(
					"No agents available for queue %s. I will try later.",
					q.Name))
			}
		}

		if len(q.PipelinesInProgress) > 0 {
			for _, pid := range q.PipelinesInProgress {
				fmt.Println(fmt.Sprintf(
					"Analyzing pipeline %s of the queue %s",
					pid, q.Name,
				))
				err = s.AnalyzePipeline(pid, q, allQueues)
				if err != nil {
					fmt.Println("Error on analyze pipeline " + pid + ": " + err.Error())
				}
			}
		}

	}

	return ans, nil
}

func (s *SimpleTaskScheduler) AnalyzePipeline(pid string, q queues.Queue, allQueues []queues.Queue) error {
	allTasksDone := true
	var p tasks.Pipeline

	// Retrieve pipeline data
	req := &schema.Request{
		Route: v1.Schema.GetTaskRoute("pipeline_show"),
		Options: map[string]interface{}{
			":id": pid,
		},
		Target: &p,
	}

	err := s.Fetcher.Handle(req)
	if err != nil {
		return err
	}

	if p.IsDag() {
		allTasksDone, err = s.elaboratePipelineDag(&p, q, allQueues)
	} else if len(p.Chain) > 0 {
		allTasksDone, err = s.elaboratePipelineChain(&p, q, allQueues)

	} else if len(p.Chord) > 0 {
		// POST: Chord pipeline
		//       I need wait for all tasks in group before run
		//       the finals tasks.
		allTasksDone, err = s.elaboratePipelineChord(&p, q, allQueues)

	} else {
		// POST: Groups pipeline
		//       If all tasks are completed i can delete the pipeline from the queue

		for _, t := range p.Group {
			if p.Tasks[t].Status == msetting.TASK_STATE_WAIT {
				allTasksDone = false
				break
			}
		}

	}

	if allTasksDone {

		fmt.Println(fmt.Sprintf("Pipeline %s completed.", pid))

		req := &schema.Request{
			Route: v1.Schema.GetQueueRoute("del_pipeline_in_progress"),
			Options: map[string]interface{}{
				":qid": q.Qid,
				":pid": pid,
			},
		}

		_, err := s.Fetcher.HandleAPIResponse(req)
		if err != nil {
			if req.Response != nil {
				fmt.Println("ERROR: ", req.Response.StatusCode)
				fmt.Println(string(req.ResponseRaw))
			}
			return err
		}

		fmt.Println(fmt.Sprintf("Delete pipeline %s from queue %s (%s)",
			pid, q.Name, q.Qid))

		// Update end time of the pipeline
		req = &schema.Request{
			Route: v1.Schema.GetTaskRoute("pipeline_completed"),
			Options: map[string]interface{}{
				":id": pid,
			},
		}

		_, err = s.Fetcher.HandleAPIResponse(req)
		if err != nil {
			if req.Response != nil {
				fmt.Println("ERROR: ", req.Response.StatusCode)
				fmt.Println(string(req.ResponseRaw))
			}
			return err
		}
	} else {
		fmt.Println(fmt.Sprintf("Pipeline %s running. Nothing to do.", pid))
	}

	return nil
}

func (s *DefaultTaskScheduler) elaboratePipelineChord(p *tasks.Pipeline, q queues.Queue, allQueues []queues.Queue) (bool, error) {
	var err error
	var errGroup error
	var errChord error

	pipelineInError := false
	allTasksDone := true

	for _, t := range p.Group {
		if p.Tasks[t].Status == msetting.TASK_STATE_WAIT || p.Tasks[t].Status == msetting.TASK_STATE_RUNNING {
			allTasksDone = false
			break
		} else if p.Tasks[t].Result == msetting.TASK_RESULT_FAILED ||
			p.Tasks[t].Result == msetting.TASK_RESULT_ERROR {
			errGroup = errors.New(fmt.Sprintf("Task %s in failed.", p.Tasks[t].ID))
			pipelineInError = true
			break
		}
	}

	if pipelineInError {
		// POST: Set in error all chord tasks
		for _, t := range p.Chord {
			if p.Tasks[t].Status == msetting.TASK_STATE_WAIT {
				if errGroup != nil {
					err = s.FailTask(p.Tasks[t].ID, p.Tasks[t].Queue, q.OrgID,
						"Task in error a cause to errors with other "+
							"tasks of the pipeline: "+errGroup.Error())
				} else {
					err = s.FailTask(p.Tasks[t].ID, p.Tasks[t].Queue, q.OrgID,
						"Task in error a cause to errors with other "+
							"tasks of the pipeline.")
				}
			}
		}
	} else if allTasksDone {
		// POST: we need run the chord tasks

		for _, t := range p.Chord {

			if pipelineInError {

				if p.Tasks[t].Result != msetting.TASK_RESULT_FAILED &&
					p.Tasks[t].Result != msetting.TASK_RESULT_ERROR {
					errMsg := "."
					if errGroup != nil {
						errMsg = fmt.Sprintf(": %s", errGroup.Error())
					} else if errChord != nil {
						errMsg = fmt.Sprintf(": %s", errChord.Error())
					}

					// POST: set the task in error
					err = s.FailTask(p.Tasks[t].ID, p.Tasks[t].Queue, q.OrgID,
						"Task in error a cause to errors with other "+
							"tasks of the pipeline"+errMsg)
				}
				// else I already set the task in error.

				continue
			}

			if p.Tasks[t].Status == msetting.TASK_STATE_RUNNING {
				// POST: nothing to do. we wait for the end.
				allTasksDone = false
				break
			}

			if p.Tasks[t].Status == msetting.TASK_STATE_STOPPED ||
				p.Tasks[t].Status == msetting.TASK_STATE_ASK_STOP ||
				(p.Tasks[t].Status == msetting.TASK_STATE_DONE &&
					(p.Tasks[t].Result == msetting.TASK_RESULT_ERROR ||
						p.Tasks[t].Result == msetting.TASK_RESULT_FAILED)) {
				pipelineInError = true
				errChord = errors.New(fmt.Sprintf(
					"Task %s failed.", p.Tasks[t].ID,
				))
				continue
			}

			if p.Tasks[t].Status == msetting.TASK_STATE_WAIT {
				allTasksDone = false
				if p.Tasks[t].Queue == q.Name &&
					!q.HasTaskInWaiting(p.Tasks[t].ID) &&
					!q.HasTaskInRunning(p.Tasks[t].ID) {
					// POST: The task
					err = s.addTaskToQueueOf(p.Tasks[t].ID, p.Tasks[t].Queue, q, allQueues)
					if err != nil {
						fmt.Println("Error on add task " + p.Tasks[t].ID +
							" in queue " + p.Tasks[t].Queue)
					}

					fmt.Println(fmt.Sprintf(
						"For pipeline %s added task %s to queue (%s).",
						p.ID, p.Tasks[t].ID, p.Tasks[t].Queue))

				} else if p.Tasks[t].Queue != q.Name {

					// Retrieve queue data
					var qTask *queues.Queue = nil

					qTask = findOrgQueue(allQueues, q.OrgID, p.Tasks[t].Queue)

					if qTask == nil || (!qTask.HasTaskInWaiting(p.Tasks[t].ID) && !qTask.HasTaskInRunning(p.Tasks[t].ID)) {
						// POST: If qTask is nil means that the queue is not present yet.
						err = s.addTaskToQueueOf(p.Tasks[t].ID, p.Tasks[t].Queue, q, allQueues)
						if err != nil {
							fmt.Println("Error on add task " + p.Tasks[t].ID +
								" in queue " + p.Tasks[t].Queue)
						} else {
							fmt.Println(fmt.Sprintf("For pipeline %s added task %s to queue (%s).",
								p.ID, p.Tasks[t].ID, p.Tasks[t].Queue))
						}
					}
				}
				break
			}
		}
	}

	return allTasksDone, err
}

func (s *DefaultTaskScheduler) elaboratePipelineChain(p *tasks.Pipeline, q queues.Queue, allQueues []queues.Queue) (bool, error) {
	var err error

	allTasksDone := true

	// POST: Chain pipeline
	// I need check if there is a new task to inject
	pipelineInError := false

	for _, t := range p.Chain {

		fmt.Println(fmt.Sprintf(
			"For pipeline %s the task %s is in state %s with result %s.",
			p.ID, p.Tasks[t].ID, p.Tasks[t].Status, p.Tasks[t].Result,
		))

		if pipelineInError {
			// POST: set the task in error
			err = s.FailTask(p.Tasks[t].ID, p.Tasks[t].Queue, q.OrgID,
				"Task in error a cause to errors with other "+
					"tasks of the pipeline")

			continue
		}

		if p.Tasks[t].Status == msetting.TASK_STATE_RUNNING {
			// POST: nothing to do. we wait for the end.
			allTasksDone = false
			break
		}

		if p.Tasks[t].Status == msetting.TASK_STATE_STOPPED ||
			p.Tasks[t].Status == msetting.TASK_STATE_ASK_STOP ||
			(p.Tasks[t].Status == msetting.TASK_STATE_DONE &&
				(p.Tasks[t].Result == msetting.TASK_RESULT_ERROR ||
					p.Tasks[t].Result == msetting.TASK_RESULT_FAILED)) {
			pipelineInError = true
			continue
		}

		if p.Tasks[t].Status == msetting.TASK_STATE_WAIT {
			allTasksDone = false

			if p.Tasks[t].Queue == q.Name &&
				!q.HasTaskInWaiting(p.Tasks[t].ID) &&
				!q.HasTaskInRunning(p.Tasks[t].ID) {
				// POST: The task
				err = s.addTaskToQueueOf(p.Tasks[t].ID, p.Tasks[t].Queue, q, allQueues)
				if err != nil {
					fmt.Println("Error on add task " + p.Tasks[t].ID +
						" in queue " + p.Tasks[t].Queue)
				} else {
					fmt.Println(fmt.Sprintf("For pipeline %s added task %s to queue (%s).",
						p.ID, p.Tasks[t].ID, p.Tasks[t].Queue))
				}
			} else if p.Tasks[t].Queue != q.Name {
				// Retrieve queue data
				var qTask *queues.Queue = nil

				qTask = findOrgQueue(allQueues, q.OrgID, p.Tasks[t].Queue)

				if qTask == nil || (!qTask.HasTaskInWaiting(p.Tasks[t].ID) && !qTask.HasTaskInRunning(p.Tasks[t].ID)) {

					// POST: If qTask is nil means that the queue is not present yet.
					err = s.addTaskToQueueOf(p.Tasks[t].ID, p.Tasks[t].Queue, q, allQueues)
					if err != nil {
						fmt.Println("Error on add task " + p.Tasks[t].ID +
							" in queue " + p.Tasks[t].Queue)
					} else {
						fmt.Println(fmt.Sprintf("For pipeline %s added task %s to queue (%s).",
							p.ID, p.Tasks[t].ID, p.Tasks[t].Queue))
					}
				}

			}
			break
		}

	}

	return allTasksDone, err
}

func (s *DefaultTaskScheduler) elaborateQueue(queue queues.Queue, nodeQueues []queues.NodeQueues) (map[string][]string, error) {
	ans := make(map[string][]string, 0)

	// Retrieve the list of agents with the specified queues
	validAgents := AvailableSlots(queue, nodeQueues, s.Agents, s.DefaultQueue)
	if len(validAgents) == 0 {
		return ans, nil
	}
	sort.Sort(specs.NodeSlotsList(validAgents))

	free := 0
	for _, n := range validAgents {
		free += n.AvailableSlot
	}

	for _, tid := range queue.Waiting {
		if free == 0 {
			break
		}

		// Ensure that the task is not completed.
		tdata, err := s.Fetcher.GetTask(tid)
		if err != nil {
			return ans, errors.New(fmt.Sprintf(
				"Error on retrieve data of the task %s to queue %s (%s): %s."+
					" Waiting next cycle.",
				tid,
				queue.Name,
				queue.Qid,
				err.Error()))
		}
		taskCandidate := tasks.NewTaskFromJson(tdata)

		if taskCandidate.Status == msetting.TASK_STATE_DONE ||
			taskCandidate.Status == msetting.TASK_STATE_STOPPED ||
			taskCandidate.Status == msetting.TASK_STATE_ASK_STOP {

			// Removing task from queue.
			_, err = s.Fetcher.QueueDelTaskInWaiting(queue.Qid, tid)
			if err != nil {
				return ans, errors.New(fmt.Sprintf(
					"Error on remove the task %s already complete from queue %s (%s): %s."+
						" Waiting next cycle.",
					tid,
					queue.Name,
					queue.Qid,
					err.Error()))
			}
			continue
		}

		// The first node with free slots that can run the project of the
		// task (projects override of the agent token). The task stays in
		// the queue when no node allows its project.
		if key := PickNode(validAgents, s.Agents, taskCandidate.ProjectID); key != "" {
			ans[key] = append(ans[key], tid)
			free--
		}
	}

	return ans, nil
}

// PickNode returns the key of the first node with a free slot that can
// run the tasks of the project and takes the slot ("" if none).
func PickNode(slots []specs.NodeSlots, agents map[string]nodes.Node, projectID string) string {
	for i := range slots {
		if slots[i].AvailableSlot <= 0 {
			continue
		}
		if agent, ok := agents[slots[i].Key]; ok && !agent.AllowsProject(projectID) {
			continue
		}
		slots[i].AvailableSlot--
		return slots[i].Key
	}
	return ""
}

// findOrgQueue returns the queue of the organization with the name in
// input or nil.
func findOrgQueue(all []queues.Queue, orgID, name string) *queues.Queue {
	for idx := range all {
		if all[idx].Name == name && all[idx].OrgID == orgID {
			return &all[idx]
		}
	}
	return nil
}

// addTaskToQueueOf adds the task of a pipeline of the queue q to the
// queue name of the same organization: the qid is used directly when
// the queue is known.
func (s *DefaultTaskScheduler) addTaskToQueueOf(tid, name string, q queues.Queue, all []queues.Queue) error {
	if name == "" {
		name = s.DefaultQueue
	}
	if name == q.Name {
		return s.AddTask2QueueByQid(tid, q.Qid)
	}
	if qt := findOrgQueue(all, q.OrgID, name); qt != nil {
		return s.AddTask2QueueByQid(tid, qt.Qid)
	}
	return s.AddTask2Queue(tid, name, q.OrgID)
}

// AvailableSlots returns the free slots of the nodes for the tasks of the
// queue. Only the nodes of the organization of the queue are used: the
// tasks of an organization never run on the agents of another one.
func AvailableSlots(queue queues.Queue, nodeQueues []queues.NodeQueues,
	agents map[string]nodes.Node, defaultQueue string) []specs.NodeSlots {
	validAgents := []specs.NodeSlots{}
	if queue.OrgID == "" {
		// Queue without organization (created before the organizations):
		// no agent can run its tasks.
		return validAgents
	}
	isDefaultQueue := queue.Name == defaultQueue

	for _, node := range nodeQueues {
		nodeKey := NodeKey(node.AgentKey, node.NodeId)
		agent, ok := agents[nodeKey]
		if !ok || agent.OrgID != queue.OrgID {
			continue
		}
		slot := specs.NodeSlots{Key: nodeKey}
		if maxTasks, ok := agent.Queues[queue.Name]; ok {
			tt, ok := node.Queues[queue.Name]
			if !ok {
				slot.AvailableSlot = maxTasks
				validAgents = append(validAgents, slot)
			} else if len(tt) < maxTasks {
				slot.AvailableSlot = maxTasks - len(tt)
				validAgents = append(validAgents, slot)
			}
		} else if isDefaultQueue && !agent.Standalone {
			// The default queue uses the concurrency of the node.
			if qtasks, ok := node.Queues[queue.Name]; ok {
				if len(qtasks) < agent.Concurrency {
					slot.AvailableSlot = agent.Concurrency - len(qtasks)
					validAgents = append(validAgents, slot)
				}
			} else {
				slot.AvailableSlot = agent.Concurrency
				validAgents = append(validAgents, slot)
			}
		}
	}
	return validAgents
}

// elaboratePipelineDag sends the tasks of the DAG whose dependencies
// ended with success and fails the tasks that depend on a failed task.
// It returns true when all the tasks are ended.
func (s *DefaultTaskScheduler) elaboratePipelineDag(p *tasks.Pipeline, q queues.Queue, allQueues []queues.Queue) (bool, error) {
	step, err := p.NextDagStep()
	if err != nil {
		return false, err
	}

	for _, name := range step.ToFail {
		t := p.Tasks[name]
		fmt.Println(fmt.Sprintf("For pipeline %s the task %s (%s) fails: a dependency failed.",
			p.ID, name, t.ID))
		if ferr := s.FailTask(t.ID, t.Queue, q.OrgID,
			"Task in error a cause to the failure of a dependency in the pipeline."); ferr != nil {
			err = ferr
		}
	}

	for _, name := range step.Ready {
		t := p.Tasks[name]
		if t.Node != "" {
			// Already assigned to an agent.
			continue
		}
		qTask := findOrgQueue(allQueues, q.OrgID, t.Queue)
		if qTask != nil && (qTask.HasTaskInWaiting(t.ID) || qTask.HasTaskInRunning(t.ID)) {
			continue
		}
		if aerr := s.addTaskToQueueOf(t.ID, t.Queue, q, allQueues); aerr != nil {
			fmt.Println("Error on add task " + t.ID + " in queue " + t.Queue)
			err = aerr
			continue
		}
		fmt.Println(fmt.Sprintf("For pipeline %s added task %s (%s) to queue %s.",
			p.ID, name, t.ID, t.Queue))
	}

	return step.Completed && len(step.ToFail) == 0, err
}
