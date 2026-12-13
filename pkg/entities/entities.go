/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package entities

import (
	"errors"
)

type MottainaiEntity string

const (
	Webhooks      MottainaiEntity = "webhooks"
	Tasks         MottainaiEntity = "tasks"
	Secrets       MottainaiEntity = "secrets"
	Users         MottainaiEntity = "users"
	Plans         MottainaiEntity = "plans"
	Pipelines     MottainaiEntity = "pipelines"
	Nodes         MottainaiEntity = "nodes"
	Namespaces    MottainaiEntity = "namespaces"
	Tokens        MottainaiEntity = "tokens"
	Artefacts     MottainaiEntity = "artefacts"
	Storages      MottainaiEntity = "storage"
	Organizations MottainaiEntity = "organizations"
	Settings      MottainaiEntity = "settings"
	Queues        MottainaiEntity = "queues"
	NodeQueues    MottainaiEntity = "nodequeues"
	Projects      MottainaiEntity = "projects"
	Aliases       MottainaiEntity = "aliases"
)

func GetMottainaiEntities() []MottainaiEntity {
	return []MottainaiEntity{
		Webhooks,
		Tasks,
		Secrets,
		Users,
		Plans,
		Pipelines,
		Nodes,
		Namespaces,
		Tokens,
		Artefacts,
		Storages,
		Organizations,
		Settings,
		Queues,
		NodeQueues,
		Projects,
		Aliases,
	}
}

func NewMottainaiEntity(e string) (MottainaiEntity, error) {
	var ans MottainaiEntity
	var err error = nil

	switch e {
	case "webhooks":
		ans = Webhooks
	case "tasks":
		ans = Tasks
	case "secrets":
		ans = Secrets
	case "users":
		ans = Users
	case "plans":
		ans = Plans
	case "pipelines":
		ans = Pipelines
	case "nodes":
		ans = Nodes
	case "namespaces":
		ans = Namespaces
	case "tokens":
		ans = Tokens
	case "artefacts":
		ans = Artefacts
	case "storages":
		ans = Storages
	case "aliases":
		ans = Aliases
	case "organizations":
		ans = Organizations
	case "settings":
		ans = Settings
	case "queues":
		ans = Queues
	case "nodequeues":
		ans = NodeQueues
	case "projects":
		ans = Projects
	default:
		err = errors.New("Invalid entity string")
	}
	return ans, err
}

func (e *MottainaiEntity) String() string {
	switch *e {
	case Webhooks:
		return "webhooks"
	case Tasks:
		return "tasks"
	case Secrets:
		return "secrets"
	case Users:
		return "users"
	case Plans:
		return "plans"
	case Pipelines:
		return "pipelines"
	case Nodes:
		return "nodes"
	case Namespaces:
		return "namespaces"
	case Tokens:
		return "tokens"
	case Artefacts:
		return "artefacts"
	case Storages:
		return "storage"
	case Organizations:
		return "organizations"
	case Settings:
		return "settings"
	case Queues:
		return "queues"
	case NodeQueues:
		return "nodequeues"
	case Projects:
		return "projects"
	}
	return ""
}
