/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package queuesapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	echo "github.com/labstack/echo/v5"
)

// TestQueueRoutes checks that the echo router resolves the queue routes
// that use different parameter names at the same position.
func TestQueueRoutes(t *testing.T) {
	e := echo.New()
	all := v1.Schema.Groups()
	for _, gname := range []string{"queues", "nodequeues"} {
		for name, r := range all[gname] {
			name := gname + "/" + name
			r.ToEcho(e, func(c *echo.Context) error {
				vals := []string{}
				for _, pv := range c.PathValues() {
					vals = append(vals, pv.Name+"="+pv.Value)
				}
				return c.String(http.StatusOK, name+" "+strings.Join(vals, ","))
			})
		}
	}
	cases := map[string]string{
		"GET /api/v1/queues":                "queues/show_all ",
		"GET /api/v1/queues/name/foo":       "queues/get_qid name=foo",
		"GET /api/v1/queues/q1":             "queues/show qid=q1",
		"POST /api/v1/queues/name/x":        "queues/create name=x",
		"DELETE /api/v1/queues/q1":          "queues/delete qid=q1",
		"POST /api/v1/queues/q1/tasks/t1":   "queues/add_task qid=q1,tid=t1",
		"DELETE /api/v1/queues/q1/tasks/t1": "queues/del_task qid=q1,tid=t1",
		"POST /api/v1/queues/q1/reset":      "queues/reset qid=q1",
		"GET /api/v1/nodequeues/node/n1":    "nodequeues/show_byagent nodeid=n1",
		"GET /api/v1/nodequeues/n1":         "nodequeues/show id=n1",
		"PUT /api/v1/nodequeues/tasks/q/t1": "nodequeues/add_task queue=q,tid=t1",
		"DELETE /api/v1/nodequeues":         "nodequeues/delete ",
	}
	for req, want := range cases {
		p := strings.SplitN(req, " ", 2)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(p[0], p[1], nil))
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Errorf("%s: %d %q (want %q)", req, rec.Code, rec.Body.String(), want)
		}
	}
}
