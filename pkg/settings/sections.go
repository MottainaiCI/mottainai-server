/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package setting

import (
	"fmt"
	"strings"
	"time"

	v "github.com/spf13/viper"
)

// StatsConfig configures the job that updates the daily task statistics.
type StatsConfig struct {
	Enable bool `mapstructure:"enable" json:"enable" yaml:"enable"`
	// Interval between two updates (Go duration, e.g. 15m).
	Interval string `mapstructure:"interval" json:"interval,omitempty" yaml:"interval,omitempty"`
	// Days recalculated on the first execution after the start.
	HistoryDays int `mapstructure:"history_days" json:"history_days,omitempty" yaml:"history_days,omitempty"`
	// Days recalculated on the next executions (today included).
	LookbackDays int `mapstructure:"lookback_days" json:"lookback_days,omitempty" yaml:"lookback_days,omitempty"`
}

func (c *StatsConfig) GetInterval() (time.Duration, error) {
	d, err := time.ParseDuration(c.Interval)
	if err != nil {
		return 0, fmt.Errorf("invalid stats.interval %q: %w", c.Interval, err)
	}
	if d < time.Minute {
		return 0, fmt.Errorf("stats.interval must be at least 1m")
	}
	return d, nil
}

// AuditConfig configures the audit trail of the instance.
type AuditConfig struct {
	// RetentionEnable enables the cleanup job on this instance: with
	// more instances enable it only on one of them (the secondary nodes
	// don't run the queries of the cleanup).
	RetentionEnable bool `mapstructure:"retention_enable" json:"retention_enable" yaml:"retention_enable"`
	// RetentionDays enables the cleanup of the audit events older than
	// the number of days (0: the events are never removed).
	RetentionDays int `mapstructure:"retention_days" json:"retention_days,omitempty" yaml:"retention_days,omitempty"`
	// Interval between two cleanups (Go duration, default 1h).
	CleanupInterval string `mapstructure:"cleanup_interval" json:"cleanup_interval,omitempty" yaml:"cleanup_interval,omitempty"`
}

// GetCleanupInterval returns the interval of the cleanup (min 1m).
func (c *AuditConfig) GetCleanupInterval() (time.Duration, error) {
	if c.CleanupInterval == "" {
		return time.Hour, nil
	}
	d, err := time.ParseDuration(c.CleanupInterval)
	if err != nil {
		return 0, fmt.Errorf("invalid audit.cleanup_interval %q: %w", c.CleanupInterval, err)
	}
	if d < time.Minute {
		return 0, fmt.Errorf("audit.cleanup_interval must be at least 1m")
	}
	return d, nil
}

// SwaggerConfig configures the exposure of the OpenAPI spec and of
// the Swagger UI.
type SwaggerConfig struct {
	Enable bool `mapstructure:"enable" json:"enable" yaml:"enable"`
	// Base path of the UI. The spec is available at <path>/doc.json.
	Path string `mapstructure:"path" json:"path,omitempty" yaml:"path,omitempty"`
	// Visibility of UI and spec: public, user (logged users) or admin.
	Visibility string `mapstructure:"visibility" json:"visibility,omitempty" yaml:"visibility,omitempty"`
	// API groups exposed (e.g. tasks, namespaces, orgs). Empty means all.
	Include []string `mapstructure:"include" json:"include,omitempty" yaml:"include,omitempty"`
	// API groups hidden. Applied after include.
	Exclude []string `mapstructure:"exclude" json:"exclude,omitempty" yaml:"exclude,omitempty"`
	// Hide the routes used only by the agents (nodes, queues, ...).
	HideInternal bool `mapstructure:"hide_internal" json:"hide_internal" yaml:"hide_internal"`
}

const (
	SwaggerVisibilityPublic = "public"
	SwaggerVisibilityUser   = "user"
	SwaggerVisibilityAdmin  = "admin"
)

func (c *SwaggerConfig) GetVisibility() string {
	switch strings.ToLower(c.Visibility) {
	case SwaggerVisibilityPublic:
		return SwaggerVisibilityPublic
	case SwaggerVisibilityAdmin:
		return SwaggerVisibilityAdmin
	default:
		return SwaggerVisibilityUser
	}
}

// IsGroupVisible returns true if the API group must be exposed.
func (c *SwaggerConfig) IsGroupVisible(group string) bool {
	group = strings.ToLower(group)
	if len(c.Include) > 0 {
		found := false
		for _, g := range c.Include {
			if strings.ToLower(g) == group {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	for _, g := range c.Exclude {
		if strings.ToLower(g) == group {
			return false
		}
	}
	return true
}

func (c *Config) GetStats() *StatsConfig     { return &c.Stats }
func (c *Config) GetAudit() *AuditConfig     { return &c.Audit }
func (c *Config) GetSwagger() *SwaggerConfig { return &c.Swagger }

func genSectionsDefault(viper *v.Viper) {
	viper.SetDefault("storage.encryption_key", "")
	viper.SetDefault("storage.encryption_ticket_ttl", 0)
	// lxd-compose defaults (helpers_security.NewDKAOptsDefault)
	viper.SetDefault("storage.encryption_dka.time_iterations", 3)
	viper.SetDefault("storage.encryption_dka.memory_usage", 64*1024)
	viper.SetDefault("storage.encryption_dka.key_length", 32)
	viper.SetDefault("storage.encryption_dka.parallelism", 4)

	viper.SetDefault("audit.retention_enable", false)
	viper.SetDefault("audit.retention_days", 0)
	viper.SetDefault("audit.cleanup_interval", "1h")
	viper.SetDefault("stats.enable", true)
	viper.SetDefault("stats.interval", "15m")
	viper.SetDefault("stats.history_days", 90)
	viper.SetDefault("stats.lookback_days", 2)

	viper.SetDefault("swagger.enable", false)
	viper.SetDefault("swagger.path", "/api/v1/docs")
	viper.SetDefault("swagger.visibility", SwaggerVisibilityUser)
	viper.SetDefault("swagger.include", []string{})
	viper.SetDefault("swagger.exclude", []string{})
	viper.SetDefault("swagger.hide_internal", true)
}
