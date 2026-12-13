/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
)

// UserPage is a page of the users (in community mode the managers see
// also the users outside their organizations with only id and name).
type UserPage struct {
	Items    []user.User `json:"items"`
	Total    int         `json:"total"`
	Page     int         `json:"page"`
	PageSize int         `json:"page_size"`
}

// UserListPage returns a page of the users visible by the user.
func UserListPage(c HttpClient, p PageOpts) (*UserPage, error) {
	ans := &UserPage{}
	err := routeCall(c, v1.Schema.GetUserRoute("show_all"), p.apply(map[string]interface{}{}), nil, ans)
	return ans, err
}

// UserListAll returns all the users (all the pages) that match the
// search.
func UserListAll(c HttpClient, search string, pageSize int) ([]user.User, error) {
	if pageSize <= 0 {
		pageSize = 500
	}
	list := []user.User{}
	for page := 1; ; page++ {
		p, err := UserListPage(c, PageOpts{Page: page, PageSize: pageSize, Search: search})
		if err != nil {
			return list, err
		}
		list = append(list, p.Items...)
		if len(p.Items) == 0 || len(list) >= p.Total {
			return list, nil
		}
	}
}
