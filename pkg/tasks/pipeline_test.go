/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"fmt"
	"testing"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

func TestPipeline(t *testing.T) {

	config := setting.NewConfig(nil)
	// Set env variable
	config.Viper.SetEnvPrefix(setting.MOTTAINAI_ENV_PREFIX)
	config.Viper.AutomaticEnv()
	config.Viper.SetTypeByDefaultValue(true)
	config.Unmarshal()

	pipe := &Pipeline{}
	pipe.Group = []string{"test", "test1"}

	m := make(map[string]Task)
	test := Task{Namespace: "boh"}
	test1 := Task{Namespace: "bar"}
	m["test"] = test
	m["test1"] = test1

	pipe.Tasks = m

	test_res := pipe.ToMap(true)
	fmt.Println(test_res)

	pipe2 := NewPipelineFromMap(test_res)

	if pipe2.Tasks["test"].Namespace != "boh" {
		t.Error("Invalid namespace for ", pipe2.Tasks["test"])
	}
	if pipe2.Tasks["test1"].Namespace != "bar" {
		t.Error("Invalid namespace for ", pipe2.Tasks["test1"])
	}
}
