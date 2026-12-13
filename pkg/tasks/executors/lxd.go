/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"

	"os"
	"path"
	"strings"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	lxd_compose_log "github.com/MottainaiCI/lxd-compose/pkg/logger"
	lxd_compose_specs "github.com/MottainaiCI/lxd-compose/pkg/specs"

	viper "github.com/spf13/viper"
)

func NewLxdExecutor(config *setting.Config) *LxdExecutor {
	return &LxdExecutor{
		TaskExecutor: &TaskExecutor{
			Context: NewExecutorContext(),
			Config:  config,
		},
	}
}

// LxdExecutor runs the tasks in LXD or Incus containers (task types lxd
// and incus) through the backends of lxd-compose.
type LxdExecutor struct {
	*TaskExecutor
	Executor lxdBackend
	// TaskType selects the backend: lxd (LXD 6) or incus.
	TaskType string
}

func (e *LxdExecutor) Prune() {
	// TODO
}

func (l *LxdExecutor) Setup(docID string) error {
	// NOTE: the errors of the setup (e.g. secrets not available) stop
	// the task.
	if err := l.TaskExecutor.Setup(docID); err != nil {
		return err
	}

	var err error
	var configPathDir string = path.Join(l.Config.GetAgent().BuildPath, "/lxc/")

	if len(l.Config.GetAgent().LxdConfigDir) > 0 {
		// TODO: handle path
		configPathDir = l.Config.GetAgent().LxdConfigDir
	}

	// Lxd compose code require his config
	lxdc_config := lxd_compose_specs.NewLxdComposeConfig(viper.New())
	lxdc_config.GetLogging().PushProgressBar = true
	lxdc_config.GetLogging().Color = true
	lxdc_logger := lxd_compose_log.NewLxdCLogger(lxdc_config)
	lxdc_logger.SetAsDefault()

	waitSleep := 0

	sec, okType := l.Config.GetAgent().LxdCacheRegistry["wait_sleep"]
	if okType {
		if i, e := strconv.Atoi(sec); e == nil && i > 0 {
			waitSleep = i
		}
	}

	taskType := l.TaskType
	if taskType == "" {
		taskType = TaskTypeLxd
	}
	l.Executor = newLxdBackend(taskType,
		l.Config.GetAgent().LxdEndpoint,
		configPathDir,
		l.Config.GetAgent().LxdEphemeralContainers,
		l, // LxdExecutor implements LxdCExecutorEmitter
	)
	l.Executor.SetWaitSleep(waitSleep)
	// We use always lxd-compose P2P Mode because we haven't
	// remote name in task specs
	l.Executor.SetP2PMode(true)
	l.Executor.SetLocalDisable(l.Config.GetAgent().LxdDisableLocal)
	l.Executor.SetExcludedRemotes(l.Config.GetAgent().LxdExcludedRemotes)

	err = l.Executor.Setup()
	if err != nil {
		return (errors.New("Error on setup LXD Executor: " + err.Error()))
	}

	return nil
}

func (l *LxdExecutor) ResolveCachedImage(task_info tasks.Task) (string, bool, string, error) {
	var cachedImage bool = false
	var imageFingerprint string

	sharedName, err := l.TaskExecutor.CreateSharedImageName(&task_info)
	if err != nil {
		return "", cachedImage, sharedName, err
	}

	if len(task_info.Image) > 0 {

		// NOTE: If cache image is enable and cache clean is disable then i
		//       search for image with sharedName between all remotes and I use
		//       fingerprint instead of task_info.Image.
		//       If cache image is enable and cache clean is enable I ignore
		//       caching because at the end of the process I delete aliases from
		//       existing image (if existing in local remote).
		if len(task_info.CacheImage) > 0 {
			cachedImage = true

			if len(task_info.CacheClean) == 0 {

				if imageFingerprint = l.Executor.FindImageFingerprint(sharedName); imageFingerprint != "" {
					l.Report("Cached image found: " + imageFingerprint + " " + sharedName)
					if imageFingerprint, err = l.PullImage(imageFingerprint); err != nil {
						return "", cachedImage, sharedName, err
					}
					l.Report(fmt.Sprintf("Pulling image %s: DONE!", imageFingerprint))
				}
			}
		}

		if imageFingerprint == "" {
			// POST: Cache image is disable or not caching image found.
			if imageFingerprint, err = l.PullImage(task_info.Image); err != nil {
				return "", cachedImage, sharedName, err
			}
			l.Report(fmt.Sprintf("Pulling image %s: DONE!", imageFingerprint))
		}
	}

	return imageFingerprint, cachedImage, sharedName, nil
}

func (l *LxdExecutor) InitContainer(containerName string, mapping ArtefactMapping) (string, error) {
	// Push workdir to container
	var err error
	var localWorkDir, targetHomeDir string

	targetHomeDir = strings.TrimRight(l.Context.ContainerPath(""), "/") + "/"

	if len(l.Context.SourceDir) > 0 {
		// NOTE: Last / it's needed to avoid to drop last directory on push directory
		localWorkDir = strings.TrimRight(l.Context.SourceDir, "/") + "/"
	} else {
		// NOTE: I use BuildDir to avoid execution of low level mkdir command
		//       on container. We can replace this with a mkdir to target
		localWorkDir = strings.TrimRight(l.Context.BuildDir, "/") + "/"
	}

	// Create workdir on container
	// Inside container I use the same path configured on agent with task id
	err = l.Executor.RecursivePushFile(containerName, localWorkDir, l.Context.RootTaskDir)
	if err != nil {
		return "", err
	}

	// Create artefactdir on container
	err = l.Executor.RecursivePushFile(containerName,
		strings.TrimRight(l.Context.ArtefactDir, "/")+"/", mapping.ArtefactPath)
	if err != nil {
		return "", err
	}
	// Inject: decrypt the storages just before pushing them on the
	// container and remove the plain files from the host after the push.
	encrypted := l.Context.StorageKey != nil
	if err := l.InjectStorage(l.Context.StorageDir); err != nil {
		return "", err
	}
	// Create storagedir on container
	err = l.Executor.RecursivePushFile(containerName,
		strings.TrimRight(l.Context.StorageDir, "/")+"/", mapping.StoragePath)
	if encrypted {
		os.RemoveAll(l.Context.StorageDir)
		os.MkdirAll(l.Context.StorageDir, os.ModePerm)
	}
	if err != nil {
		return "", err
	}

	// Secret files: pushed from the tmpfs directory of the agent (files
	// 0600) and removed from the container when the execution ends.
	if l.Context.SecretsDir != "" {
		err = l.Executor.RecursivePushFile(containerName,
			strings.TrimRight(l.Context.SecretsDir, "/")+"/", tasks.SecretsContainerDir)
		if err != nil {
			return "", errors.New("error on push secret files: " + err.Error())
		}
	}

	return targetHomeDir, nil
}

// removeSecretFiles removes the secret files from the container (before
// the pull of the artefacts and the commit of the cache image).
func (l *LxdExecutor) removeSecretFiles(containerName string) {
	if l.Context.SecretsDir == "" {
		return
	}
	if err := l.Executor.DeleteContainerDir(containerName, tasks.SecretsContainerDir); err != nil {
		l.Report("Warn: error on remove secret files from container: " + err.Error())
	}
}

func (l *LxdExecutor) Play(docId string) (int, error) {
	var imageFingerprint, containerName, sharedName string
	var cachedImage bool = false
	var err error

	task_info, err := tasks.FetchTask(l.MottainaiClient, docId)
	if err != nil {
		return 1, err
	}

	imageFingerprint, cachedImage, sharedName, err = l.ResolveCachedImage(task_info)
	if err != nil {
		return 1, err
	}

	mapping := l.Context.ResolveArtefacts(ArtefactMapping{
		ArtefactPath: task_info.ArtefactPath,
		StoragePath:  task_info.StoragePath,
	})

	l.Context.Report(l)

	if err := l.DownloadArtefacts(l.Context.ArtefactDir, l.Context.StorageDir); err != nil {
		return 1, err
	}

	l.Report("Completed phase of artefacts download!")

	containerName = l.GetContainerName(&task_info)
	ephemeral := l.Config.GetAgent().LxdEphemeralContainers
	if cachedImage {
		ephemeral = false
	}

	l.Report(">> Creating container " + containerName + "...")
	err = l.Executor.LaunchContainerType(
		containerName, imageFingerprint,
		l.Config.GetAgent().LxdProfiles,
		map[string]string{},
		ephemeral,
	)
	if err != nil {
		l.Report("Creating container error: " + err.Error())
		return 1, err
	}
	defer l.Executor.DeleteContainer(containerName)

	// Wait for ip. TODO: Move this to a task option.
	err = l.Executor.WaitIpOfContainer(containerName, 30)
	if err != nil {
		l.Report("Container is without ip: " + err.Error())
		return 1, err
	}

	// Push workdir to container
	var targetHomeDir string

	targetHomeDir, err = l.InitContainer(containerName, mapping)
	if err != nil {
		l.Report("Error on initialize container: " + err.Error())
		return 1, err
	}

	exec := StateExecution{
		Request: &StateRequest{
			ContainerID: containerName,
			CacheImage:  sharedName,
			Prune:       false,
		},
		Status: "prepare",
		Result: -1,
	}

	// Run execution in background
	go l.ExecCommand(&exec, targetHomeDir, &task_info)

	return l.Handle(&exec, mapping)
}

func (l *LxdExecutor) Handle(exec *StateExecution, mapping ArtefactMapping) (int, error) {
	var err error
	var task_info tasks.Task

	starttime := time.Now()

	// Clean local ArtefactDir to retrieve result files
	if err = os.RemoveAll(l.Context.ArtefactDir); err != nil {
		l.Report("Warn: (cleanup failed on " + l.Context.ArtefactDir + ") : " + err.Error())
	}

	for {
		time.Sleep(1 * time.Second)
		now := time.Now()
		task_info, err = tasks.FetchTask(l.MottainaiClient, l.Context.DocID)
		if err != nil {
			l.Report(err.Error())
			return 0, nil
		}
		timedout := (task_info.TimeOut != 0 && (now.Sub(starttime).Seconds() > task_info.TimeOut))

		if task_info.IsStopped() || timedout {
			if exec.Status == "prepare" {
				// Wait until execution is on state running
				continue
			}

			// Stop container. I can't stop running lxd exec command
			err = l.Executor.DoAction2Container(exec.Request.ContainerID, "stop")
			if err != nil {
				l.Report("Error on stop container: " + err.Error())
				return 1, err
			}
			return l.HandleTaskStop(timedout)
		}

		if exec.Status != "prepare" && exec.Status != "running" {
			break
		}

	} // end for

	l.Report("Container execution terminated")
	l.removeSecretFiles(exec.Request.ContainerID)

	if (exec.Status == "error" && task_info.PushOnFailure()) || exec.Status == "done" {

		// Pull ArtefactDir from container
		err = l.Executor.RecursivePullFile(exec.Request.ContainerID, mapping.ArtefactPath,
			l.Context.ArtefactDir, true)
		if err != nil {
			return 1, err
		}

		l.Report("Upload of artifacts starts")
		err = l.UploadArtefacts(l.Context.ArtefactDir)
		if err != nil {
			return 1, err
		}
		l.Report("Upload of artifacts terminated")
	}

	if exec.Status == "error" {
		return exec.Result, exec.Error
	}

	err = l.HandleCacheImagePush(exec, mapping, &task_info)
	if err != nil {
		return 1, err
	}

	return exec.Result, nil
}

// Push image to a specific remote notes (use LXD/Incus protocol)
func (l *LxdExecutor) PushImage(fingerprint string, alias string) error {
	remote, okremote := l.Config.GetAgent().LxdCacheRegistry["remote"]
	if !okremote {
		return fmt.Errorf("No remote param found under lxd_cache_registry.")
	}
	return l.Executor.PushTaskImage(fingerprint, alias, remote, func(m string) { l.Report(m) })
}

// Create image on local LXD instance from an active container.
func (l *LxdExecutor) CommitImage(containerName, aliasName string, task *tasks.Task) (string, error) {
	var description string

	// Initialize properties for images
	properties := map[string]string{}
	aliases := []string{aliasName}

	if task.Source != "" {
		description = fmt.Sprintf("Mottainai generated Image from %s for %s",
			task.Image, task.Source)
		properties["source"] = task.Image
	} else {
		description = fmt.Sprintf("Mottainai generated Image from %s", task.Image)
	}

	properties["description"] = description
	if task.Directory != "" {
		properties["directory"] = task.Directory
	}

	compression, _ := l.Config.GetAgent().LxdCacheRegistry["compression_algorithm"]

	return l.Executor.CreateImageFromContainer(containerName, aliases, properties, compression, true)
}

func (l *LxdExecutor) HandleCacheImagePush(exec *StateExecution, mapping ArtefactMapping, task_info *tasks.Task) error {
	var err error
	var imageFingerprint string

	containerName := exec.Request.ContainerID
	sharedName := exec.Request.CacheImage

	if len(task_info.CacheImage) > 0 {

		l.Report("Try to clean artefacts and storage directories from container before create cached image...")

		// Delete old directories of storage and artefacts
		err = l.Executor.DeleteContainerDir(containerName, mapping.ArtefactPath)
		if err != nil {
			l.Report("WARNING: Error on clean artefacts dir on container: " + err.Error())
			// Ignore error. I'm not sure that is the right thing.
		}

		err = l.Executor.DeleteContainerDir(containerName, mapping.StoragePath)
		if err != nil {
			l.Report("WARNING: Error on clean storage dir on container: " + err.Error())
			// Ignore error. I'm not sure that is the right thing.
		}

		// Stop container for create image.
		err = l.Executor.DoAction2Container(containerName, "stop")
		if err != nil {
			l.Report("Error on stop container: " + err.Error())
			return err
		}

		l.Report("Saving container with alias " + sharedName)
		imageFingerprint, err = l.CommitImage(containerName, sharedName, task_info)
		if err != nil {
			return err
		}

		crType, okType := l.Config.GetAgent().LxdCacheRegistry["type"]
		if !okType || crType == "" {
			// If cache_registry type is not present i use p2p mode.
			crType = "p2p"
		} else if crType != "p2p" && crType != "server" {
			l.Report("WARNING: Found invalid cache_registry type. I force p2p.")
			crType = "p2p"
		}

		if crType == "server" {
			// Push image to remote
			if err = l.PushImage(imageFingerprint, sharedName); err != nil {
				l.Report("Failed pushing image to cache registry: " + err.Error())
			} else {
				l.Report("Image pushed to cache registry successfully")
			}
		}

	} else {

		l.Report("Container execution terminated")

	}

	return nil
}

func (l *LxdExecutor) PullImage(imageAlias string) (string, error) {
	return l.Executor.PullTaskImage(imageAlias, func(m string) { l.Report(m) })
}

func (l *LxdExecutor) ExecCommand(execution *StateExecution, targetHomeDir string, task *tasks.Task) (int, error) {
	instruction := NewInstructionFromTaskWithDebug(*task, "pwd && ls -liah && ")
	instruction.SetTaskEnvVariables(task, l.Context)
	// Env secrets only in the environment of the exec (never in the
	// container config).
	l.InjectSecretsEnv(instruction)
	env := instruction.EnvironmentMap()

	instruction.Report(l)

	// Set workdir as HOME
	env["HOME"] = targetHomeDir

	res, err := l.Executor.RunCommandWithOutput(
		execution.Request.ContainerID, instruction.ToScript(), env,
		l, // output writecloser
		l, // err write closer
		instruction.EntrypointList(),
		// For the moment ignore uid,gid and cwd.
		nil, nil, "",
	)

	// NOTE: If I stop a running container for interrupt execution
	// waitOperation doesn't return error but an empty map as opAPI.
	// I consider it as an error.
	if err == nil {
		execution.Result = res
		l.Report(fmt.Sprintf("========> Execution Exit with value (%d)\n",
			execution.Result))

	} else {
		l.Report(fmt.Sprintf("========> Execution Interrupted (%s)\n",
			err.Error()))
		execution.Result = 1
		execution.Error = fmt.Errorf("Execution Interrupted")
	}
	if execution.Result == 0 {
		execution.Status = "done"
	} else {
		execution.Status = "error"
	}

	return execution.Result, execution.Error
}

func (l *LxdExecutor) GetContainerName(task *tasks.Task) string {
	var ans string

	if task.Image != "" {
		image := task.Image
		if len(task.Image) > 20 {
			image = task.Image[:19]
		}

		// To avoid error: Container name isn't a valid hostname
		// I replace any . with -.
		// I can't use / because it's used for snapshots.
		ans = "mottainai-" +
			strings.Replace(strings.Replace(image, "/", "-", -1), ".", "-", -1) +
			"-" + task.ID
	} else {
		ans = "mottainai-" + task.ID
	}

	return ans
}
