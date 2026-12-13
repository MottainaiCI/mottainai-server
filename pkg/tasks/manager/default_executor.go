/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

func SupportedExecutors(config *setting.Config) *TaskHandler {
	se := map[string]interface{}{}

	for _, ex := range config.GetAgent().SupportedExecutors {
		switch ex {
		case "docker":
			se["docker"] = DockerPlayer(config)
		case "lxd":
			se["lxd"] = LxdPlayer(config)
		case "incus":
			se["incus"] = IncusPlayer(config)
		case "ssh":
			se["ssh"] = SshPlayer(config)
		case "opentofu":
			se["opentofu"] = OpenTofuPlayer(config)
		case "lxd-compose":
			se["lxd-compose"] = LxdComposePlayer(config)
		case "ssh-compose":
			se["ssh-compose"] = SshComposePlayer(config)
		case "gitlab":
			se["gitlab"] = GitlabPlayer(config)
		case "argo":
			se["argo"] = ArgoPlayer(config)
			/*
				case "kubernetes":
					se["kubernetes"] = KubernetesPlayer(config)
			*/
		}

	}

	return &TaskHandler{Tasks: se, Config: config}
}

func GenDefaultTaskHandler(config *setting.Config) *TaskHandler {
	if len(config.GetAgent().SupportedExecutors) > 0 {
		return SupportedExecutors(config)
	}

	return &TaskHandler{Tasks: map[string]interface{}{

		"docker_execute": DockerPlayer(config),
		"docker":         DockerPlayer(config),
		//"kubernetes":      KubernetesPlayer(config),
		"lxd":   LxdPlayer(config),
		"incus": IncusPlayer(config),
		"ssh":   SshPlayer(config),
		// Executors of the repositories (enabled by default only the
		// tools that don't require a configuration of the agent).
		"opentofu":    OpenTofuPlayer(config),
		"lxd-compose": LxdComposePlayer(config),
		"ssh-compose": SshComposePlayer(config),
		"gitlab":      GitlabPlayer(config),
		"argo":        ArgoPlayer(config),
	},
		Config: config,
	}
}
