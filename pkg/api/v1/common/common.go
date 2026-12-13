/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package common contains the helpers shared by the modules of the
// API v1: request context, binding of the JSON bodies and mapping of
// the errors of the managers to the HTTP status codes.
package common

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	binding "github.com/MottainaiCI/mottainai-server/pkg/binding"
	"github.com/MottainaiCI/mottainai-server/pkg/context"
	event "github.com/MottainaiCI/mottainai-server/pkg/event"
	"github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	quota "github.com/MottainaiCI/mottainai-server/pkg/quota"

	echo "github.com/labstack/echo/v5"
)

// Middlewares of the authorization used by the modules.
var (
	// The user must be signed in (session, API token or basic auth).
	SignIn = context.Toggle(&context.ToggleOptions{SignInRequired: true})
	// The user must be signed in or the request comes from an agent.
	SignInOrAgent = context.Toggle(&context.ToggleOptions{
		SignInRequired: true,
		AgentAllowed:   true,
	})
	// The user must be a system administrator (superadmin).
	Admin = context.Toggle(&context.ToggleOptions{AdminRequired: true})
)

// Ctx returns the Mottainai context of the request.
func Ctx(c *echo.Context) *context.Context { return context.FromEcho(c) }

// Actor returns the actor of the request for the managers.
func Actor(c *echo.Context) orgmanager.Actor {
	return Ctx(c).Actor()
}

// BindJSON decodes the JSON body (whatever the Content-Type) and
// validates it with the binding tags. An empty body is an empty form.
func BindJSON[T any](c *echo.Context) (T, error) {
	var f T
	if body := c.Request().Body; body != nil {
		if err := json.NewDecoder(body).Decode(&f); err != nil && !errors.Is(err, io.EOF) {
			return f, echo.NewHTTPError(http.StatusBadRequest, "invalid JSON body: "+err.Error())
		}
	}
	if err := binding.Validate(&f); err != nil {
		return f, echo.NewHTTPError(http.StatusUnprocessableEntity, err.Error())
	}
	return f, nil
}

// Status maps the errors of the managers to the HTTP status codes.
func Status(err error) int {
	switch {
	case errors.Is(err, orgmanager.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, orgmanager.ErrForbidden):
		return http.StatusForbidden
	case errors.Is(err, orgmanager.ErrConflict):
		return http.StatusConflict
	case errors.Is(err, orgmanager.ErrInvalid):
		return http.StatusBadRequest
	case quota.IsExceeded(err):
		return http.StatusInsufficientStorage
	case errors.Is(err, quota.ErrNotEmpty):
		return http.StatusConflict
	}
	var he *echo.HTTPError
	if errors.As(err, &he) {
		return he.Code
	}
	return http.StatusInternalServerError
}

// Error writes the error as JSON {"status": "ko", "error": ...}.
func Error(c *echo.Context, err error) error {
	msg := err.Error()
	var he *echo.HTTPError
	if errors.As(err, &he) && he.Message != "" {
		msg = he.Message
	}
	return c.JSON(Status(err), event.APIResponse{
		Processed: "true",
		Status:    "ko",
		Error:     msg,
	})
}

// Reply writes the data (200) or the error. A nil data is an action
// completed ({"status": "ok"}).
func Reply(c *echo.Context, data interface{}, err error) error {
	if err != nil {
		return Error(c, err)
	}
	if data == nil {
		return c.JSON(http.StatusOK, event.APIResponse{
			ObjType:   "action",
			Processed: "true",
			Status:    "ok",
		})
	}
	return c.JSON(http.StatusOK, data)
}

// Created writes the result of the creation of an object.
func Created(c *echo.Context, id, objType string) error {
	return c.JSON(http.StatusCreated, event.APIResponse{
		ID:        id,
		ObjType:   objType,
		Processed: "true",
		Status:    "ok",
	})
}
