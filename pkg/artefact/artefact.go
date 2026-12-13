/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package artefact

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

type Artefact struct {
	ID        string `json:"ID"`
	Name      string `form:"name" json:"name"`
	Path      string `json:"path" form:"path"`
	Task      int    `json:"task" form:"task"`
	Namespace int    `json:"namespace" form:"namespace"`
}

func NewFromJson(data []byte) Artefact {
	var t Artefact
	json.Unmarshal(data, &t)
	return t
}

func (a *Artefact) CleanFromNamespace(namespace string, config *setting.Config) {
	//NamespacePath
	os.RemoveAll(filepath.Join(config.GetStorage().NamespacePath, namespace,
		a.Path, a.Name))
}

func (a *Artefact) CleanFromTask(config *setting.Config) {
	os.RemoveAll(filepath.Join(config.GetStorage().ArtefactPath,
		strconv.Itoa(a.Task), a.Path, a.Name))
}

func NewFromMap(t map[string]interface{}) Artefact {

	var (
		name      string
		path      string
		task      int
		namespace int
	)

	if str, ok := t["name"].(string); ok {
		name = str
	}
	if str, ok := t["path"].(string); ok {
		path = str
	}
	if str, ok := t["task"].(int); ok {
		task = str
	}
	if w, ok := t["namespace"].(int); ok {
		namespace = w
	}

	Artefact := Artefact{
		Name:      name,
		Path:      path,
		Task:      task,
		Namespace: namespace,
	}
	return Artefact
}
