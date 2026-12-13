/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package context

import (
	"net/http"

	binding "github.com/MottainaiCI/mottainai-server/pkg/binding"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"

	echo "github.com/labstack/echo/v5"
)

// Adapters of the handlers with the database (and a form) to echo
// handlers. The form is bound and validated with pkg/binding: on error
// the response is 400/422.

// DB adapts a handler without return value.
func DB(h func(*Context, *database.Database)) echo.HandlerFunc {
	return func(ec *echo.Context) error {
		c := FromEcho(ec)
		h(c, c.DB())
		return nil
	}
}

// DBE adapts a handler that returns an error.
func DBE(h func(*Context, *database.Database) error) echo.HandlerFunc {
	return func(ec *echo.Context) error {
		c := FromEcho(ec)
		return h(c, c.DB())
	}
}

// DBS adapts a handler that returns the body (text/plain).
func DBS(h func(*Context, *database.Database) string) echo.HandlerFunc {
	return func(ec *echo.Context) error {
		c := FromEcho(ec)
		body := h(c, c.DB())
		if c.Written() {
			return nil
		}
		return ec.String(http.StatusOK, body)
	}
}

// Bind binds and validates the form of the request.
func (c *Context) Bind(target interface{}) error {
	return binding.Bind(c.Context, target)
}

// BindForm returns the form of the request. On error the response is
// written and ok is false.
func BindForm[T any](c *Context) (form T, ok bool) {
	if err := binding.Bind(c.Context, &form); err != nil {
		c.Context.Echo().HTTPErrorHandler(c.Context, err)
		return form, false
	}
	return form, true
}

// Form adapts a handler with the form as first argument.
func Form[T any](h func(T, *Context, *database.Database)) echo.HandlerFunc {
	return func(ec *echo.Context) error {
		c := FromEcho(ec)
		var f T
		if err := binding.Bind(ec, &f); err != nil {
			return err
		}
		h(f, c, c.DB())
		return nil
	}
}

// FormE adapts a handler with the form as first argument that returns
// an error.
func FormE[T any](h func(T, *Context, *database.Database) error) echo.HandlerFunc {
	return func(ec *echo.Context) error {
		c := FromEcho(ec)
		var f T
		if err := binding.Bind(ec, &f); err != nil {
			return err
		}
		return h(f, c, c.DB())
	}
}

// DBFormE adapts a handler with the form as last argument that returns
// an error.
func DBFormE[T any](h func(*Context, *database.Database, T) error) echo.HandlerFunc {
	return func(ec *echo.Context) error {
		c := FromEcho(ec)
		var f T
		if err := binding.Bind(ec, &f); err != nil {
			return err
		}
		return h(c, c.DB(), f)
	}
}
