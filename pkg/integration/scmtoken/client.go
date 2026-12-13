/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package scmtoken

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// HTTPClient is the client of the API requests (replaced by the tests).
var HTTPClient = &http.Client{Timeout: 60 * time.Second}

// MaxPages limits the pages read by a listing.
const MaxPages = 50

// APIError is an error returned by the API of the platform.
type APIError struct {
	Method, Path string
	Status       int
	Body         string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s %s: HTTP %d %s", e.Method, e.Path, e.Status, e.Body)
}

// IsStatus returns true if err is an APIError with the status.
func IsStatus(err error, status int) bool {
	var e *APIError
	return errors.As(err, &e) && e.Status == status
}

// Client calls the REST API of an instance with a token.
type Client struct {
	// APIBase is the URL of the API without final slash (e.g.
	// https://codeberg.org/api/v1).
	APIBase string
	Token   string
	Auth    func(r *http.Request, token string)
}

// Do executes a request: in (if not nil) is the JSON body, out (if not
// nil) receives the JSON response.
func (c *Client) Do(ctx context.Context, method, path string, query url.Values, in, out interface{}) (http.Header, error) {
	u := c.APIBase + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "MottainaiCI")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Auth != nil {
		c.Auth(req, c.Token)
	}
	resp, err := HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return resp.Header, &APIError{Method: method, Path: path, Status: resp.StatusCode, Body: string(msg)}
	}
	if out != nil && resp.StatusCode != http.StatusNoContent {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out); err != nil {
			return resp.Header, fmt.Errorf("%s %s: invalid response: %w", method, path, err)
		}
	}
	return resp.Header, nil
}

// List reads all the pages of a listing: pageParam/sizeParam are the
// names of the parameters (Gitea: page/limit, GitLab: page/per_page).
// The listing stops at the first page shorter than size.
func List[T any](ctx context.Context, c *Client, path string, query url.Values, sizeParam string, size int) ([]T, error) {
	ans := []T{}
	q := url.Values{}
	for k, v := range query {
		q[k] = v
	}
	q.Set(sizeParam, strconv.Itoa(size))
	for page := 1; page <= MaxPages; page++ {
		q.Set("page", strconv.Itoa(page))
		var items []T
		if _, err := c.Do(ctx, http.MethodGet, path, q, nil, &items); err != nil {
			return nil, err
		}
		ans = append(ans, items...)
		if len(items) < size {
			break
		}
	}
	return ans, nil
}
