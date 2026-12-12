/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package token

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ErrInvalidExpiration is returned for an invalid expiration.
var ErrInvalidExpiration = errors.New("invalid expiration")

// NeverExpires is the value of the expiration that disables it.
const NeverExpires = "never"

// ParseDuration parses a duration with the suffix "d" for the days
// (e.g. 90d) or a Go duration (e.g. 720h).
func ParseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "d") {
		days, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
		if err != nil || days <= 0 {
			return 0, fmt.Errorf("%w: %s", ErrInvalidExpiration, s)
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%w: %s", ErrInvalidExpiration, s)
	}
	return d, nil
}

// ParseExpires converts the expiration in input to a RFC3339 date. It
// accepts a duration (see ParseDuration) or a RFC3339 date. An empty
// string means no expiration.
func ParseExpires(s string, now time.Time) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	var exp time.Time
	if d, err := ParseDuration(s); err == nil {
		exp = now.Add(d)
	} else if t, err := time.Parse(time.RFC3339, s); err == nil {
		exp = t
	} else {
		return "", fmt.Errorf("%w %s: use a duration (e.g. 720h, 90d) or a RFC3339 date",
			ErrInvalidExpiration, s)
	}
	if !exp.After(now) {
		return "", fmt.Errorf("%w: the expiration must be in the future", ErrInvalidExpiration)
	}
	return exp.UTC().Format(time.RFC3339), nil
}

// Policy is the validity policy of the API tokens (web.token_default_ttl
// and web.token_max_ttl).
type Policy struct {
	// Validity of the tokens created without expiration (empty: never
	// expire, or MaxTTL when defined).
	DefaultTTL string
	// Max validity of the tokens (empty: unlimited).
	MaxTTL string
}

// Validate checks the durations of the policy.
func (p Policy) Validate() error {
	for _, d := range []string{p.DefaultTTL, p.MaxTTL} {
		if strings.TrimSpace(d) == "" {
			continue
		}
		if _, err := ParseDuration(d); err != nil {
			return err
		}
	}
	return nil
}

// Expiration returns the expiration (RFC3339, empty for no expiration)
// of a token created or renewed at the time now with the expiration
// requested (a duration, a RFC3339 date, "never" or empty for the
// default).
func (p Policy) Expiration(requested string, now time.Time) (string, error) {
	var max time.Time
	if strings.TrimSpace(p.MaxTTL) != "" {
		d, err := ParseDuration(p.MaxTTL)
		if err != nil {
			return "", err
		}
		max = now.Add(d)
	}

	requested = strings.TrimSpace(requested)
	switch requested {
	case NeverExpires:
		if !max.IsZero() {
			return "", fmt.Errorf("%w: the tokens expire within %s (web.token_max_ttl)",
				ErrInvalidExpiration, p.MaxTTL)
		}
		return "", nil
	case "":
		requested = p.DefaultTTL
		if strings.TrimSpace(requested) == "" {
			requested = p.MaxTTL
		}
	}

	exp, err := ParseExpires(requested, now)
	if err != nil || exp == "" || max.IsZero() {
		return exp, err
	}
	t, _ := time.Parse(time.RFC3339, exp)
	if t.After(max) {
		return "", fmt.Errorf("%w: the max validity of the tokens is %s (web.token_max_ttl)",
			ErrInvalidExpiration, p.MaxTTL)
	}
	return exp, nil
}
