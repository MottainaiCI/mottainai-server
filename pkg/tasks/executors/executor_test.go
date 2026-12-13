//go:build !all
// +build !all

/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"testing"

	fakes "github.com/MottainaiCI/mottainai-server/tests/fakes"

	"github.com/MottainaiCI/mottainai-server/pkg/event"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

func TestTaskExecutor(t *testing.T) {
	t.Parallel()
	config := setting.NewConfig(nil)
	// Set env variable
	config.Viper.SetEnvPrefix(setting.MOTTAINAI_ENV_PREFIX)
	config.Viper.AutomaticEnv()
	config.Viper.SetTypeByDefaultValue(true)
	config.Unmarshal()

	ctx := NewExecutorContext()

	// NOTE: never remove os.TempDir() (it's the system /tmp).
	dir := t.TempDir()

	config.GetWeb().AppName = "test"
	//TODO: Slim context :(
	ctx.ArtefactDir = dir
	ctx.BuildDir = dir
	ctx.StorageDir = dir
	ctx.NamespaceDir = dir
	ctx.BuildDir = dir
	ctx.SourceDir = dir
	ctx.RootTaskDir = dir
	ctx.RealRootDir = dir
	ctx.DocID = "foo"
	f := &fakes.FakeHttpClient{}

	var Taskfield1, Taskfield2 string
	f.SetTaskFieldCalls(func(a string, b string) (event.APIResponse, error) {
		Taskfield1 = a
		Taskfield2 = b
		return event.APIResponse{}, nil
	})
	e := &TaskExecutor{Context: ctx, Config: config}
	e.MottainaiClient = f
	e.ExitStatus(20)
	// TODO : Replace hardcoded exit_status with reflect lookup on map tag
	if Taskfield1 != "exit_status" {
		t.Error("Failed first field encode")
	}

	if Taskfield2 != "20" {
		t.Error("Failed second field encode")
	}

}
