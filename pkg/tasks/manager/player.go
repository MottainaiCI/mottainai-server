/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"errors"
	"fmt"
	"strconv"

	executors "github.com/MottainaiCI/mottainai-server/pkg/tasks/executors"
)

const SETUP_ERROR_MESSAGE = "Setup phase error: "

type Player struct {
	TaskID       string
	NodeUniqueId string
}

func NewPlayer(taskid, nid string) *Player {
	return &Player{
		TaskID:       taskid,
		NodeUniqueId: nid,
	}
}

func (p *Player) EarlyFail(e executors.Executor, TaskID, reason string) {
	err := e.Setup(p.TaskID)
	if err != nil {
		e.Fail(SETUP_ERROR_MESSAGE + err.Error())
	}
	e.Fail(reason)
}

func (p *Player) Start(e executors.Executor) (int, error) {
	defer e.Clean()
	err := e.Setup(p.TaskID)
	if err != nil {
		// FIXME: This is incorrect if task is sent again to same node cause of error
		// and agent is not working on it anymore
		if err.Error() == executors.ABORT_DUPLICATE_ERROR {
			e.Fail(SETUP_ERROR_MESSAGE + err.Error())
			return 1, errors.New(SETUP_ERROR_MESSAGE + err.Error())
			//return 0, nil // Ignore task return and do nothing
		}
		e.Fail("Setup phase error: " + err.Error())
		return 1, errors.New(SETUP_ERROR_MESSAGE + err.Error())
	}

	res, err := e.Play(p.TaskID)
	if err != nil {
		//if err.Error() == ABORT_EXECUTION_ERROR {
		//		return 0, nil
		//	}
		fmt.Println("Task in error")
		errmsg := "Play phase error (Exit with: " + strconv.Itoa(res) + ") : " + err.Error()
		e.Fail(errmsg)
		return res, errors.New(errmsg)
	} else {
		e.Success(res)
	}

	e.ExitStatus(res)

	return res, err
}
