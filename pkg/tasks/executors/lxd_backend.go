/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"fmt"

	lxd_compose "github.com/MottainaiCI/lxd-compose/pkg/executor"
	lxdc_base "github.com/MottainaiCI/lxd-compose/pkg/executor/base"
	lxdc_incus "github.com/MottainaiCI/lxd-compose/pkg/executor/incus"
	lxdc_lxd "github.com/MottainaiCI/lxd-compose/pkg/executor/lxd"
	lxd_compose_specs "github.com/MottainaiCI/lxd-compose/pkg/specs"
)

// Task types (and executors of the agent) of the container executor: the
// same executor runs on LXD or on Incus through the backends of
// lxd-compose.
const (
	TaskTypeLxd   = "lxd"
	TaskTypeIncus = "incus"
)

// lxdBackend is the LXD or Incus executor of lxd-compose with the
// operations used by the tasks. The operations with the clients of the
// servers (different types for LXD and Incus) are implemented by the
// adapters.
type lxdBackend interface {
	lxd_compose.LxdCExecutor

	SetWaitSleep(s int)
	LaunchContainerType(name, fingerprint string, profiles []string, configMap map[string]string, ephemeral bool) error
	DoAction2Container(name, action string) error
	CreateImageFromContainer(containerName string, aliases []string,
		properties map[string]string, compressionAlgorithm string, public bool) (string, error)

	// FindImageFingerprint returns the fingerprint of an image (alias or
	// fingerprint) searched on the remotes (empty if not found).
	FindImageFingerprint(image string) string
	// PullTaskImage downloads the image (alias or fingerprint) on the local
	// server if missing and returns its fingerprint.
	PullTaskImage(image string, report func(string)) (string, error)
	// PushTaskImage copies a local image to the remote with the alias.
	PushTaskImage(fingerprint, alias, remote string, report func(string)) error
}

// connectionType returns the connection type of lxd-compose of a task
// type.
func connectionType(taskType string) string {
	if taskType == TaskTypeIncus {
		return lxd_compose_specs.ConnectionIncus
	}
	return lxd_compose_specs.ConnectionLxd6
}

// newLxdBackend creates the backend of the task type (lxd or incus).
func newLxdBackend(taskType, endpoint, configDir string, ephemeral bool, emitter lxdc_base.LxdCExecutorEmitter) lxdBackend {
	if connectionType(taskType) == lxd_compose_specs.ConnectionIncus {
		return &incusBackend{lxdc_incus.NewIncusExecutorWithEmitter(endpoint, configDir, []string{},
			ephemeral, true, true, emitter)}
	}
	return &lxdBackendImpl{lxdc_lxd.NewLxdExecutorWithEmitter(endpoint, configDir, []string{},
		ephemeral, true, true, emitter)}
}

// ---------------------------------------------------------------------
// LXD
// ---------------------------------------------------------------------

type lxdBackendImpl struct{ *lxdc_lxd.LxdExecutor }

func (b *lxdBackendImpl) SetWaitSleep(s int) { b.WaitSleep = s }

func (b *lxdBackendImpl) FindImageFingerprint(image string) string {
	f, _, _, _ := b.FindImage(image, "")
	return f
}

func (b *lxdBackendImpl) PullTaskImage(image string, report func(string)) (string, error) {
	report("Searching image: " + image)
	fingerprint, remote, remoteName, err := b.FindImage(image, "")
	if err != nil {
		return "", err
	}
	reportFingerprint(image, fingerprint, report)
	// Check if image is already present locally else we receive an error.
	if i, _, _ := b.LxdClient.GetImage(fingerprint); i != nil {
		report("Image " + fingerprint + " already present.")
		return fingerprint, nil
	}
	// NOTE: in concurrency images that share the same aliases could reset
	//       the aliases: after FindImage we work with the fingerprint.
	_ = b.DeleteImageAliases4Alias(image, b.LxdClient)
	report(fmt.Sprintf("Try to download image %s from remote %s...", fingerprint, remoteName))
	return fingerprint, b.DownloadImage(fingerprint, remote)
}

func (b *lxdBackendImpl) PushTaskImage(fingerprint, alias, remote string, report func(string)) error {
	if remote == b.LxdConfig.DefaultRemote {
		report("Remote server is equal to local. Nothing to push.")
		return nil
	}
	server, err := b.LxdConfig.GetInstanceServer(remote)
	if err != nil {
		return fmt.Errorf("Error on retrieve remote %s: %s", remote, err)
	}
	// Remove the alias of an image with the same alias.
	if entry, _, _ := server.GetImageAlias(alias); entry != nil {
		if i, _, _ := server.GetImage(entry.Target); i != nil {
			if err := server.DeleteImageAlias(alias); err != nil {
				report(fmt.Sprintf("WARNING: Error on delete alias to remote image %s. I try to proceed.", entry.Target))
			}
		}
	}
	if err := b.CopyImage(fingerprint, b.LxdClient, server); err != nil {
		return fmt.Errorf("Error on copy image %s: %s", fingerprint, err)
	}
	return nil
}

// ---------------------------------------------------------------------
// Incus
// ---------------------------------------------------------------------

type incusBackend struct{ *lxdc_incus.IncusExecutor }

func (b *incusBackend) SetWaitSleep(s int) { b.WaitSleep = s }

func (b *incusBackend) FindImageFingerprint(image string) string {
	f, _, _, _ := b.FindImage(image, "")
	return f
}

func (b *incusBackend) PullTaskImage(image string, report func(string)) (string, error) {
	report("Searching image: " + image)
	fingerprint, remote, remoteName, err := b.FindImage(image, "")
	if err != nil {
		return "", err
	}
	reportFingerprint(image, fingerprint, report)
	if i, _, _ := b.Client.GetImage(fingerprint); i != nil {
		report("Image " + fingerprint + " already present.")
		return fingerprint, nil
	}
	_ = b.DeleteImageAliases4Alias(image, b.Client)
	report(fmt.Sprintf("Try to download image %s from remote %s...", fingerprint, remoteName))
	return fingerprint, b.DownloadImage(fingerprint, remote)
}

func (b *incusBackend) PushTaskImage(fingerprint, alias, remote string, report func(string)) error {
	if remote == b.Config.DefaultRemote {
		report("Remote server is equal to local. Nothing to push.")
		return nil
	}
	server, err := b.Config.GetInstanceServer(remote)
	if err != nil {
		return fmt.Errorf("Error on retrieve remote %s: %s", remote, err)
	}
	if entry, _, _ := server.GetImageAlias(alias); entry != nil {
		if i, _, _ := server.GetImage(entry.Target); i != nil {
			if err := server.DeleteImageAlias(alias); err != nil {
				report(fmt.Sprintf("WARNING: Error on delete alias to remote image %s. I try to proceed.", entry.Target))
			}
		}
	}
	if err := b.CopyImage(fingerprint, b.Client, server); err != nil {
		return fmt.Errorf("Error on copy image %s: %s", fingerprint, err)
	}
	return nil
}

func reportFingerprint(image, fingerprint string, report func(string)) {
	if fingerprint == image {
		report("Use directly fingerprint " + image)
	} else {
		report("For image " + image + " found fingerprint " + fingerprint)
	}
}
