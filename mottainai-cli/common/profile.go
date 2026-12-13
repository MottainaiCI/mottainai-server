/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package common

import (
	"errors"
)

const (
	MCLI_ENV_PREFIX  = "MOTTAINAI_CLI"
	MCLI_CONFIG_NAME = "mcli-profiles"
	// NOTE: doesn't use $HOME because os.Mkdir doesn't resolve it.
	MCLI_HOME_PATH  = ".config/mottainai"
	MCLI_LOCAL_PATH = ".mottainai"
	MCLI_HEADER     = `Mottainai CLI
Copyright © 2017-2026 Mottainai

Command line interface for Mottainai clusters`
)

// NOTE: For viper unmarshal it is needed that
//       object have public attribute

type Profile struct {
	Master string `mapstructure:"master"`
	ApiKey string `mapstructure:"apikey"`
}

type ProfileConf struct {
	Profiles map[string](Profile) `mapstructure:"profiles"`
}

func NewProfileConf() *ProfileConf {
	return &ProfileConf{Profiles: make(map[string]Profile)}
}

func (p *ProfileConf) GetProfile(name string) (*Profile, error) {
	var ans *Profile = nil

	if name == "" {
		return nil, errors.New("Invalid name")
	}

	profile, ok := p.Profiles[name]

	if ok {
		ans = &profile
	}

	return ans, nil
}

func (p *ProfileConf) AddProfile(name string, master string, apikey string) error {

	if name == "" {
		return errors.New("Invalid name")
	}

	if master == "" {
		return errors.New("Invalid master url")
	}

	// If all profiles are removed then Profiles is nil
	if p.Profiles == nil {
		p.Profiles = make(map[string]Profile)
	}
	if apikey == "" {
		p.Profiles[name] = Profile{Master: master}
	} else {
		p.Profiles[name] = Profile{Master: master, ApiKey: apikey}
	}

	return nil
}

func (p *ProfileConf) RemoveProfile(name string) *Profile {
	var ans *Profile

	profile, ok := p.Profiles[name]
	if ok {
		ans = &profile
		delete(p.Profiles, name)
	}

	return ans
}

func (p *Profile) GetMaster() string {
	return p.Master
}

func (p *Profile) GetApiKey() string {
	return p.ApiKey
}
