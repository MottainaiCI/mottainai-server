/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mottainai

import (
	"encoding/json"
	"errors"
	"fmt"
	dbcommon "github.com/MottainaiCI/mottainai-server/pkg/db/common"
	dbstore "github.com/MottainaiCI/mottainai-server/pkg/db/store"
	"os"
	"path"
	"path/filepath"
	"time"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	"github.com/MottainaiCI/mottainai-server/pkg/entities"
	"github.com/MottainaiCI/mottainai-server/pkg/namespace"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/MottainaiCI/mottainai-server/pkg/storage"
)

type MottainaiExporter struct {
	Config *setting.Config
	DB     *database.Database
}

func NewExporter(config *setting.Config) *MottainaiExporter {
	return &MottainaiExporter{
		Config: config,
		DB:     database.NewDatabase(config),
	}
}

func (m *MottainaiExporter) entityData(c entities.MottainaiEntity) (interface{}, bool) {
	d := m.DB.Driver
	switch c {
	case entities.Webhooks:
		return d.AllWebHooks(), true
	case entities.Tasks:
		return d.AllTasks(m.Config), true
	case entities.Secrets:
		return d.AllSecrets(), true
	case entities.Users:
		return d.AllUsers(), true
	case entities.Plans:
		return d.AllPlans(m.Config), true
	case entities.Pipelines:
		return d.AllPipelines(m.Config), true
	case entities.Nodes:
		return d.AllNodes(), true
	case entities.Namespaces:
		return genericDocs[namespace.Namespace](d, orgmanager.NamespacesColl)
	case entities.Aliases:
		return genericDocs[namespace.Alias](d, orgmanager.AliasesColl)
	case entities.Tokens:
		return d.AllTokens(), true
	case entities.Artefacts:
		return d.AllArtefacts(), true
	case entities.Storages:
		return genericDocs[storage.Storage](d, orgmanager.StoragesColl)
	case entities.Organizations:
		return d.AllOrganizations(), true
	case entities.Settings:
		return d.AllSettings(), true
	case entities.Projects:
		return d.AllProjects(), true
	}
	// Queues and node queues are created automatically.
	return nil, false
}

// genericDocs returns the entities stored with the generic document API.
func genericDocs[T any](d database.DatabaseDriver, coll string) (interface{}, bool) {
	list, err := dbstore.Find[T](d, coll, dbcommon.Filter{}, "")
	if err != nil {
		return nil, false
	}
	return list, true
}

func (m *MottainaiExporter) Export(targetDir string, withDateDir bool) error {
	if targetDir == "" {
		return errors.New("Invalid target dir")
	}

	if withDateDir {
		now := time.Now().UTC()
		targetDir = path.Join(targetDir,
			fmt.Sprintf("%4d%02d%02d_%02d:%02d",
				now.Year(), now.Month(), now.Day(), now.Hour(), now.Minute()),
		)
	}

	if err := os.MkdirAll(targetDir, os.ModePerm); err != nil {
		return err
	}

	for _, c := range entities.GetMottainaiEntities() {
		obj, ok := m.entityData(c)
		if !ok {
			continue
		}

		data, err := json.Marshal(obj)
		if err != nil {
			return fmt.Errorf("error on marshal %s entities: %w", c, err)
		}

		targetFile := filepath.Join(targetDir, fmt.Sprintf("%s.json", c))
		if err = os.WriteFile(targetFile, data, 0640); err != nil {
			return fmt.Errorf("error on write file %s: %w", targetFile, err)
		}

		fmt.Printf("Exported entity %s to file %s.\n", c, targetFile)
	}

	return nil
}
