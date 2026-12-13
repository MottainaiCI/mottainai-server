/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package mottainai

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	"github.com/MottainaiCI/mottainai-server/pkg/entities"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	utils "github.com/MottainaiCI/mottainai-server/pkg/utils"
)

// MottainaiImporter restores the entities exported by MottainaiExporter.
// It could be used also to migrate data between different database
// engines (for example from arangodb to mongodb).
type MottainaiImporter struct {
	Config *setting.Config
	DB     *database.Database
}

func NewImporter(config *setting.Config) *MottainaiImporter {
	return &MottainaiImporter{
		Config: config,
		DB:     database.NewDatabase(config),
	}
}

func docIdentifier(doc map[string]interface{}) (string, error) {
	for _, k := range []string{"id", "ID"} {
		if v, ok := doc[k]; ok {
			switch id := v.(type) {
			case string:
				if id != "" {
					return id, nil
				}
			case float64:
				return fmt.Sprintf("%d", int64(id)), nil
			}
		}
	}
	return "", errors.New("document without id")
}

func (m *MottainaiImporter) importEntity(c entities.MottainaiEntity, inputFile string) (int, error) {
	data, err := os.ReadFile(inputFile)
	if err != nil {
		return 0, fmt.Errorf("error on read file %s: %w", inputFile, err)
	}

	objects := make([]map[string]interface{}, 0)
	if err = json.Unmarshal(data, &objects); err != nil {
		return 0, fmt.Errorf("error on parse file %s: %w", inputFile, err)
	}

	coll := m.DB.Driver.GetCollectionName(c)
	generic := ""
	switch c {
	case entities.Namespaces:
		generic = orgmanager.NamespacesColl
	case entities.Aliases:
		generic = orgmanager.AliasesColl
	case entities.Storages:
		generic = orgmanager.StoragesColl
	}
	for idx, o := range objects {
		id, err := docIdentifier(o)
		if err != nil {
			return idx, fmt.Errorf("%s: element %d: %w", c, idx, err)
		}
		if generic != "" {
			delete(o, "id")
			if err = m.DB.Driver.PutDocument(generic, id, o); err != nil {
				return idx, fmt.Errorf("%s: error on restore %s: %w", c, id, err)
			}
			continue
		}
		if err = m.DB.Driver.RestoreDoc(coll, id, o); err != nil {
			return idx, fmt.Errorf("%s: error on restore %s: %w", c, id, err)
		}
	}
	return len(objects), nil
}

func (m *MottainaiImporter) Import(backupDir string) error {
	if backupDir == "" {
		return errors.New("Invalid dir")
	}

	for _, c := range entities.GetMottainaiEntities() {
		// Queues and node queues are created automatically.
		if c == entities.Queues || c == entities.NodeQueues {
			continue
		}

		inputFile := filepath.Join(backupDir, fmt.Sprintf("%s.json", c))
		exists, err := utils.Exists(inputFile)
		if err != nil || !exists {
			fmt.Printf("File %s not found. Skipping entity %s.\n", inputFile, c)
			continue
		}

		fmt.Printf("Importing %s...\n", c)
		n, err := m.importEntity(c, inputFile)
		if err != nil {
			return err
		}
		fmt.Printf("Loaded %d %s.\n", n, c.String())
	}

	return nil
}
