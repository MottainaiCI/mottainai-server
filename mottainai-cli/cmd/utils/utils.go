/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package utils

import (
	"errors"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	viper "github.com/spf13/viper"
)

func CreateClient(config *setting.Config) (client.HttpClient, error) {
	var v *viper.Viper = config.Viper

	apiKey := v.GetString("apikey")
	apiUser := v.GetString("apiUser")
	apiPass := v.GetString("apiPass")

	if apiKey == "" && (apiUser == "" || apiPass == "") {
		return nil, errors.New("No token or credentials defined")
	}

	if v.GetString("master") == "" {
		return nil, errors.New("Invalid server URL")
	}

	var ans client.HttpClient
	if apiKey != "" {
		ans = client.NewTokenClient(v.GetString("master"), apiKey, config)
	} else {
		ans = client.NewBasicAuthClient(v.GetString("master"), apiUser, apiPass, config)
	}

	return ans, nil
}
