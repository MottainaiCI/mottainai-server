/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package config

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	v "github.com/spf13/viper"
	"gopkg.in/yaml.v2"
)

const (
	MOTTAINAI_SCHED_ENV_PREFIX = "MOTTAINAI_SCHED"
	MOTTAINAI_SCHED_CONFIGNAME = "mottainai-scheduler"
)

type Config struct {
	Viper *v.Viper `yaml:"-" json:"-"`

	// ConfigNotFound is true when the configuration file wasn't found.
	ConfigNotFound bool `mapstructure:"-" json:"-" yaml:"-"`

	General   setting.GeneralConfig `mapstructure:"general" json:"general" yaml:"general"`
	Scheduler SchedulerConfig       `mapstructure:"scheduler" json:"scheduler" yaml:"scheduler"`
	Web       WebConfig             `mapstructure:"web" json:"web" yaml:"web"`
}

type SchedulerConfig struct {
	ApiKey string `mapstructure:"api_key" json:"api_key,omitempty" yaml:"api_key,omitempty"`
	// Id of the scheduler registered on the server (default the
	// hostname).
	ID string `mapstructure:"id" json:"id,omitempty" yaml:"id,omitempty"`
	// Organization of the scheduler (optional: it's the organization of
	// the api_key, an API token of the organization created by a
	// manager). The scheduler registers itself on the server, monitors
	// only the queues of the organization and receives at runtime the
	// queues defined by the managers.
	Organization   string   `mapstructure:"organization" json:"organization,omitempty" yaml:"organization,omitempty"`
	Queues         []string `mapstructure:"queues" json:"queues,omitempty" yaml:"queues,omitempty"`
	ExcludedQueues []string `mapstructure:"excluded_queues" json:"excluded_queues,omitempty" yaml:"excluded_queues,omitempty"`

	ScheduleTimerSec         int `mapstructure:"schedule_timer_sec" json:"schedule_timer_sec,omitempty" yaml:"schedule_timer_sec,omitempty"`
	AgentDeadTimeoutSec      int `mapstructure:"agent_dead_timeout" json:"agent_dead_timeout,omitempty" yaml:"agent_dead_timeout,omitempty"`
	SyncDefaultQueueTimerSec int `mapstructure:"sync_default_queue_sec" json:"sync_default_queue_sec,omitempty" yaml:"sync_default_queue_sec,omitempty"`
	SyncNodesTimerSec        int `mapstructure:"sync_nodes_sec" json:"sync_nodes_sec,omitempty" yaml:"sync_nodes_sec,omitempty"`
	// Interval of the heartbeat (the server could change it).
	HeartbeatSec int `mapstructure:"heartbeat_sec" json:"heartbeat_sec,omitempty" yaml:"heartbeat_sec,omitempty"`
}

type WebConfig struct {
	// TODO: TO rename in API URL
	AppURL string `mapstructure:"application_url" json:"application_url" yaml:"application_url"`
}

func NewConfig(viper *v.Viper) *Config {
	if viper == nil {
		viper = v.New()
	}

	GenDefault(viper)
	return &Config{Viper: viper}
}

func (c *Config) GetGeneral() *setting.GeneralConfig {
	return &c.General
}

func (c *Config) GetScheduler() *SchedulerConfig {
	return &c.Scheduler
}

func (c *Config) GetWeb() *WebConfig {
	return &c.Web
}

func (c *Config) GenDefault() {
	GenDefault(c.Viper)
}

func GenDefault(viper *v.Viper) {

	viper.SetDefault("web.application_url", "http://127.0.0.1:9090")

	viper.SetDefault("scheduler.api_key", "")
	viper.SetDefault("scheduler.queues", []string{})
	viper.SetDefault("scheduler.excluded_queues", []string{})
	viper.SetDefault("scheduler.schedule_timer_sec", 5)
	viper.SetDefault("scheduler.agent_dead_timeout", 1200)
	// Check default queue name every hour
	viper.SetDefault("scheduler.sync_default_queue_sec", 3600)
	// Align list of nodes every 10min
	viper.SetDefault("scheduler.sync_nodes_sec", 600)
	viper.SetDefault("scheduler.heartbeat_sec", 30)
	viper.SetDefault("scheduler.id", "")
	viper.SetDefault("scheduler.organization", "")

	viper.SetDefault("general.tls_cert", "")
	viper.SetDefault("general.tls_key", "")
	viper.SetDefault("general.debug", false)
	viper.SetDefault("general.logfile", "")
	viper.SetDefault("general.client_timeout", 360)
	viper.SetDefault("general.loglevel", "info")
}

// Unmarshal reads the configuration file and the environment. A missing
// configuration file isn't an error (see ConfigNotFound); an invalid file
// is an error.
func (c *Config) Unmarshal() error {
	notFound, err := setting.ReadConfig(c.Viper)
	if err != nil {
		return err
	}
	c.ConfigNotFound = notFound
	return c.Viper.Unmarshal(&c)
}

func (c *Config) String() string {
	data, _ := c.Yaml()
	return string(data)
}

func (c *Config) Yaml() ([]byte, error) {
	return yaml.Marshal(c)
}

func (c *Config) ToMottainaiConfig() *setting.Config {
	cfg := setting.NewConfig(c.Viper)
	cfg.General = c.General
	cfg.GetWeb().AppURL = c.Web.AppURL
	cfg.GetWeb().AppSubURL = "/"

	return cfg
}
