/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package schema

import (
	"bytes"
	"encoding/gob"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"

	"github.com/MottainaiCI/mottainai-server/pkg/utils"
)

type Request struct {
	Route       Route
	Options     map[string]interface{}
	Target      interface{}
	Body        io.Reader
	ResponseRaw []byte
	Response    *http.Response
}

func (req *Request) NewAPIHTTPRequest(endpoint string) (*http.Request, error) {
	interpolations := req.Options
	relaxedInterpolations := req.Route.RemoveInterpolations(req.Options)
	req.Options = relaxedInterpolations
	httpRequest, err := req.Route.NewAPIRequest(
		endpoint,
		interpolations,
		req.Route.GetContentType(),
		req.Body,
	)
	if err != nil {
		return nil, err
	}

	var InterfaceList []interface{}
	var Strings []string
	var String string

	if req.Route.GetContentType() == "application/x-www-form-urlencoded" && req.Body == nil {
		form := url.Values{}

		for k, v := range req.Options {
			if reflect.TypeOf(v) == reflect.TypeOf(InterfaceList) {
				for _, el := range v.([]interface{}) {
					form.Add(k, el.(string))
				}
			} else if reflect.TypeOf(v) == reflect.TypeOf(Strings) {
				for _, el := range v.([]string) {
					form.Add(k, el)
				}

			} else if reflect.TypeOf(v) == reflect.TypeOf(float64(0)) {
				form.Add(k, utils.FloatToString(v.(float64)))

			} else if reflect.TypeOf(v) == reflect.TypeOf(String) {
				form.Add(k, v.(string))
			} else {
				var b bytes.Buffer
				e := gob.NewEncoder(&b)
				if err := e.Encode(v); err != nil {
					return nil, err
				}
				form.Add(k, b.String())
			}
		}

		httpRequest, err = req.Route.NewAPIRequest(
			endpoint,
			interpolations,
			req.Route.GetContentType(),
			strings.NewReader(form.Encode()))
	} else {
		q := httpRequest.URL.Query()
		for k, v := range req.Options {
			if reflect.TypeOf(v) == reflect.TypeOf(InterfaceList) {
				for _, el := range v.([]interface{}) {
					q.Add(k, el.(string))
				}
			} else if reflect.TypeOf(v) == reflect.TypeOf(Strings) {
				for _, el := range v.([]string) {
					q.Add(k, el)
				}

			} else if reflect.TypeOf(v) == reflect.TypeOf(float64(0)) {
				q.Add(k, utils.FloatToString(v.(float64)))

			} else if reflect.TypeOf(v) == reflect.TypeOf(String) {
				q.Add(k, v.(string))
			} else {
				var b bytes.Buffer
				e := gob.NewEncoder(&b)
				if err := e.Encode(v); err != nil {
					return nil, err
				}
				q.Add(k, b.String())
			}
		}
		httpRequest.URL.RawQuery = q.Encode()
	}
	return httpRequest, nil
}
