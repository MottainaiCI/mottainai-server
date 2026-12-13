/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package binding binds the requests to the forms of the API and
// validates them with the rules of the tag binding:
//
//	Required, Email, AlphaDash, AlphaDashDot, MinSize(n), MaxSize(n)
//
// The fields are bound with the tag form (or json for the JSON bodies).
// The query parameters of GET/DELETE/HEAD requests are bound with the
// tag form too.
package binding

import (
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	echo "github.com/labstack/echo/v5"
)

// ValidationError is returned when a field doesn't satisfy a rule.
type ValidationError struct {
	Field string
	Rule  string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("invalid field %s: %s", e.Field, e.Rule)
}

// Bind binds the request in target (pointer to struct) and validates
// it. The errors are *echo.HTTPError (400 for a malformed request, 422
// for a validation error).
func Bind(c *echo.Context, target interface{}) error {
	if err := bindRequest(c, target); err != nil {
		var he *echo.HTTPError
		if errors.As(err, &he) {
			return err
		}
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	if err := Validate(target); err != nil {
		return echo.NewHTTPError(http.StatusUnprocessableEntity, err.Error())
	}
	return nil
}

// pathValues returns the path parameters of the route as values: the
// REST routes (/tasks/:id/...) fill the field with the same name of the
// form (form:"id").
func pathValues(c *echo.Context) map[string][]string {
	ans := map[string][]string{}
	for _, p := range c.PathValues() {
		if p.Name == "" || p.Name == "*" {
			continue
		}
		ans[p.Name] = []string{p.Value}
	}
	return ans
}

func bindRequest(c *echo.Context, target interface{}) error {
	req := c.Request()
	// The query parameters are bound for every method: the clients send
	// the options of the requests without body in the query string.
	if err := BindValues(target, req.URL.Query(), nil); err != nil {
		return err
	}
	if req.ContentLength != 0 {
		if err := bindBody(c, target); err != nil {
			return err
		}
	}
	// The path parameters win over query and body.
	return BindValues(target, pathValues(c), nil)
}

func bindBody(c *echo.Context, target interface{}) error {
	req := c.Request()

	ct := req.Header.Get(echo.HeaderContentType)
	switch {
	case strings.HasPrefix(ct, echo.MIMEApplicationJSON):
		return echo.BindBody(c, target)
	case strings.HasPrefix(ct, echo.MIMEMultipartForm):
		form, err := c.MultipartForm()
		if err != nil {
			return err
		}
		return BindValues(target, form.Value, form.File)
	case strings.HasPrefix(ct, echo.MIMEApplicationForm), ct == "":
		values, err := c.FormValues()
		if err != nil {
			return err
		}
		return BindValues(target, values, nil)
	}
	return echo.BindBody(c, target)
}

var (
	alphaDashPattern    = regexp.MustCompile(`^[a-zA-Z0-9_-]*$`)
	alphaDashDotPattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]*$`)
	sizeRule            = regexp.MustCompile(`^(MinSize|MaxSize|Size)\((\d+)\)$`)
)

// Validate checks the rules of the tag binding of the struct fields
// (nested structs included).
func Validate(target interface{}) error {
	v := reflect.ValueOf(target)
	for v.Kind() == reflect.Ptr || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return nil
	}
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		fv := v.Field(i)
		if f.Anonymous || (fv.Kind() == reflect.Struct && f.Tag.Get("binding") == "") {
			if fv.CanAddr() {
				if err := Validate(fv.Addr().Interface()); err != nil {
					return err
				}
			}
			continue
		}
		tag := f.Tag.Get("binding")
		if tag == "" || tag == "-" {
			continue
		}
		name := fieldName(f)
		for _, rule := range strings.Split(tag, ";") {
			rule = strings.TrimSpace(rule)
			if rule == "" {
				continue
			}
			if err := checkRule(name, rule, fv); err != nil {
				return err
			}
		}
	}
	return nil
}

func fieldName(f reflect.StructField) string {
	for _, tag := range []string{"form", "json"} {
		if n := strings.Split(f.Tag.Get(tag), ",")[0]; n != "" && n != "-" {
			return n
		}
	}
	return f.Name
}

func checkRule(name, rule string, v reflect.Value) error {
	str := ""
	if v.Kind() == reflect.String {
		str = v.String()
	}
	switch {
	case rule == "Required":
		if v.IsZero() || (v.Kind() == reflect.String && strings.TrimSpace(str) == "") ||
			((v.Kind() == reflect.Slice || v.Kind() == reflect.Map) && v.Len() == 0) {
			return &ValidationError{Field: name, Rule: "required"}
		}
	case rule == "Email":
		if str != "" {
			if a, err := mail.ParseAddress(str); err != nil || a.Address != str {
				return &ValidationError{Field: name, Rule: "invalid email"}
			}
		}
	case rule == "AlphaDash":
		if !alphaDashPattern.MatchString(str) {
			return &ValidationError{Field: name, Rule: "only alphanumeric chars, '-' and '_' are admitted"}
		}
	case rule == "AlphaDashDot":
		if !alphaDashDotPattern.MatchString(str) {
			return &ValidationError{Field: name, Rule: "only alphanumeric chars, '-', '_' and '.' are admitted"}
		}
	default:
		m := sizeRule.FindStringSubmatch(rule)
		if m == nil {
			return &ValidationError{Field: name, Rule: "unknown rule " + rule}
		}
		n, _ := strconv.Atoi(m[2])
		l := 0
		switch v.Kind() {
		case reflect.String:
			l = len([]rune(str))
		case reflect.Slice, reflect.Map, reflect.Array:
			l = v.Len()
		default:
			return nil
		}
		switch {
		case m[1] == "MinSize" && l < n:
			return &ValidationError{Field: name, Rule: fmt.Sprintf("minimal size %d", n)}
		case m[1] == "MaxSize" && l > n:
			return &ValidationError{Field: name, Rule: fmt.Sprintf("maximal size %d", n)}
		case m[1] == "Size" && l != n:
			return &ValidationError{Field: name, Rule: fmt.Sprintf("size must be %d", n)}
		}
	}
	return nil
}
