/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package task

import (
	"encoding/json"
	"io"
	"regexp"
	"time"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"

	tools "github.com/MottainaiCI/mottainai-server/mottainai-cli/common"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	citasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	"fmt"
	"os"
)

func GenerateTasks(c client.HttpClient, dat map[string]interface{}, hostreg string) map[string]bool {
	reg, err := regexp.Compile(hostreg)
	if err != nil {
		panic(err)
	}
	var created = make(map[string]bool)

	var n []nodes.Node
	var q []string

	req := &schema.Request{
		Route: v1.Schema.GetNodeRoute("show_all"),
	}

	err = c.HandleRaw(req, func(b io.ReadCloser) error {
		return json.NewDecoder(b).Decode(&n)
	})
	tools.CheckError(err)

	for _, i := range n {
		// Make a Regex to say we only want
		if reg.MatchString(i.Hostname + i.NodeID) {
			q = append(q, i.Hostname+i.NodeID)
			fmt.Println("Node matched regex: ", i.Hostname+i.NodeID)
		}

	}
	for _, queue := range q {
		dat["queue"] = queue
		res, err := c.CreateTask(dat)
		if err != nil {
			panic(err)
		}
		tid := res.ID
		fmt.Println("Task "+tid+" has been created for", queue)
		created[tid] = false
	}
	return created
}
func MonitorTasks(f client.HttpClient, created map[string]bool) {
	var done int
	var res = 0
	for k := range created {
		fmt.Println("Tracking ", k)
	}

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for done < len(created) {
		<-ticker.C

		for k, v := range created {
			if v {
				continue
			}
			var t citasks.Task

			req := &schema.Request{
				Route: v1.Schema.GetTaskRoute("as_json"),
				Options: map[string]interface{}{
					":id": k,
				},
			}
			err := f.HandleRaw(req, func(b io.ReadCloser) error {
				return json.NewDecoder(b).Decode(&t)
			})
			tools.CheckError(err)

			if t.ID == "" {
				// There is no task anymore associated with it!
				done++
				created[k] = true
				res = 1
				fmt.Println("Error: No task associated with id ", k)
				continue
			}
			if t.IsDone() {
				done++
				created[k] = true
				fmt.Println("Task ", k, "Done")

				if !t.IsSuccess() {
					res = 1
					fmt.Println("Task ", k, "Fail")
				} else {
					fmt.Println("Task ", k, "Success")
				}
			}
		}
	}

	os.Exit(res)
}
