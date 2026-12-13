/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"fmt"
	"log"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/pkg/errors"

	"github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	storagecrypt "github.com/MottainaiCI/mottainai-server/pkg/storagecrypt"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
	"github.com/MottainaiCI/mottainai-server/pkg/utils"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport/http"
	ssh2 "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"golang.org/x/crypto/ssh"
)

const ABORT_EXECUTION_ERROR = "Aborting execution"
const ABORT_DUPLICATE_ERROR = "Task picked up twice"

type TaskExecutor struct {
	MottainaiClient client.HttpClient
	Context         *ExecutorContext
	Config          *setting.Config
}

type StateRequest struct {
	ContainerID   string
	CacheImage    string
	ImagesToClean []string
	Prune         bool
}

// StateExecution it's used for trace execution of
// a task. Possible states:
// [prepare] --> [running] --> [done]
//
//	|--------> [error]
type StateExecution struct {
	Request *StateRequest
	Status  string
	Error   error
	Result  int
}

func (e *StateExecution) UpdateState(status string, err error, res int) {
	e.Status = status
	if err != nil {
		e.Error = err
	}
	e.Result = res
}

func (d *TaskExecutor) HandleTaskStop(timedout bool) (int, error) {
	if timedout {
		d.Report("!! Task timeout!")
	}
	d.Report(ABORT_EXECUTION_ERROR)
	d.MottainaiClient.AbortTask()
	if timedout { // Only timeouts are considered real errors
		return 1, errors.New(ABORT_EXECUTION_ERROR)
	}
	return 0, errors.New(ABORT_EXECUTION_ERROR)
}

func (d *TaskExecutor) DownloadArtefacts(artefactdir, storagedir string) error {
	var err error
	fetcher := d.MottainaiClient
	task_info, err := tasks.FetchTask(fetcher, d.Context.DocID)
	if err != nil {
		d.Report("Couldn't get task info ", err.Error())
		return err
	}

	// With tarstream_input_spec the input of the task (namespaces and
	// artefacts of the root tasks) is a tar stream filtered and renamed
	// by the server.
	if spec := task_info.TarStreamInputSpec; spec != nil {
		download := func(id, kind string) error {
			target := artefactdir
			if !task_info.IsNamespaceMerged() {
				target = path.Join(artefactdir, id)
			}
			return fetcher.DownloadArtefactsWithSpec(id, target, kind, task_info.NamespaceFilters, spec)
		}
		for _, f := range strings.Split(task_info.RootTask, ",") {
			if f = strings.TrimSpace(f); f != "" {
				if err := download(f, "artefact"); err != nil {
					d.Report("Error on download artefacts from task " + f)
					return err
				}
			}
		}
		for _, f := range strings.Split(task_info.Namespace, ",") {
			if f = strings.TrimSpace(f); f != "" {
				if err := download(f, "namespace"); err != nil {
					d.Report("Error on download namespace " + f)
					return err
				}
			}
		}
	} else if len(task_info.RootTask) > 0 {
		for _, f := range strings.Split(task_info.RootTask, ",") {
			if len(f) > 0 {
				if task_info.IsNamespaceMerged() {
					err = fetcher.DownloadArtefactsFromTask(f, artefactdir, task_info.NamespaceFilters)
				} else {
					err = fetcher.DownloadArtefactsFromTask(f,
						path.Join(artefactdir, f),
						task_info.NamespaceFilters,
					)
				}
				if err != nil {
					d.Report("Error on download artefacts from task " + f)
					return err
				}
			}
		}
	}

	if len(task_info.Namespace) > 0 && task_info.TarStreamInputSpec == nil {
		for _, f := range strings.Split(task_info.Namespace, ",") {
			if len(f) > 0 {
				if task_info.IsNamespaceMerged() {
					err = fetcher.DownloadArtefactsFromNamespace(f, artefactdir, task_info.NamespaceFilters)
				} else {
					err = fetcher.DownloadArtefactsFromNamespace(f,
						path.Join(artefactdir, f),
						task_info.NamespaceFilters,
					)
				}
				if err != nil {
					d.Report("Error on download namespace " + f)
					return err
				}
			}
		}
	}

	if len(task_info.Storage) > 0 {
		target, err := d.prepareStorageEncryption(storagedir)
		if err != nil {
			d.Report("Error on setup storage encryption: " + err.Error())
			return err
		}
		for _, f := range strings.Split(task_info.Storage, ",") {
			if len(f) > 0 {
				err = fetcher.DownloadArtefactsFromStorage(f, target)
				if err != nil {
					d.Report("Error on download data from storage " + f)
					return err
				}
			}
		}
	}

	return nil
}

// prepareStorageEncryption requests to the server the key used to
// encrypt the storages of the task. It returns the directory where the
// storages must be downloaded: the encrypted files are decrypted in
// storagedir by InjectStorage.
func (d *TaskExecutor) prepareStorageEncryption(storagedir string) (string, error) {
	// The encryption is mandatory. The session key is negotiated once per
	// task (it could be already available for the secrets).
	key, err := d.sessionKey()
	if err != nil {
		return "", fmt.Errorf("storage encryption not available: %w", err)
	}

	enc := strings.TrimRight(storagedir, "/") + ".enc"
	if err := os.MkdirAll(enc, 0700); err != nil {
		return "", err
	}
	d.MottainaiClient.SetStorageKey(key)
	d.Context.StorageKey = key
	d.Context.EncStorageDir = enc
	d.Report("Storage encryption enabled (" + storagecrypt.Scheme + ")")
	return enc, nil
}

// clearStorageKey wipes the key of the task.
func (d *TaskExecutor) clearStorageKey() {
	if d.Context.StorageKey != nil {
		d.Context.StorageKey.Wipe()
		d.Context.StorageKey = nil
		d.MottainaiClient.SetStorageKey(nil)
	}
}

// InjectStorage decrypts the storages in storagedir. It's called by the
// executors just before mounting/pushing storagedir in the container.
// The encrypted files and the key are removed.
func (d *TaskExecutor) InjectStorage(storagedir string) error {
	if d.Context.StorageKey == nil {
		return nil
	}
	key := d.Context.StorageKey
	enc := d.Context.EncStorageDir

	defer func() {
		d.clearStorageKey()
		os.RemoveAll(enc)
		d.Context.EncStorageDir = ""
	}()

	n, err := key.DecryptTree(enc, storagedir, true)
	if err != nil {
		d.Report("Error on decrypt storage files: " + err.Error())
		return err
	}
	d.Report(fmt.Sprintf("Decrypted %d storage files", n))
	return nil
}

func (d *TaskExecutor) UploadArtefacts(folder string) error {
	var filterRegexp []*regexp.Regexp = make([]*regexp.Regexp, 0)
	fetcher := d.MottainaiClient
	task_info, err := tasks.FetchTask(fetcher, d.Context.DocID)
	if err != nil {
		d.Report("Couldn't get task info ", err.Error())
		return err
	}

	for _, filter := range task_info.ArtefactPushFilters {
		r, e := regexp.Compile(filter)
		if e != nil {
			d.Report("Failed compiling regex (" + filter + "):" + e.Error())
			return err
		}
		filterRegexp = append(filterRegexp, r)
	}

	// Tar stream transfer (agent.transfer_mode: tar or the
	// tarstream_output_spec of the task): the push filters are
	// inclusions, so with filters the files are sent one by one. The
	// specfile is applied by the server.
	tarMode, compression := fetcher.TarTransfer()
	outputSpec := task_info.TarStreamOutputSpec
	if outputSpec != nil {
		tarMode, compression = true, fetcher.TransferCompression()
	}
	if tarMode && len(filterRegexp) == 0 {
		msg := "Uploading the artefacts as tar stream (" + compression + ")"
		if outputSpec != nil {
			msg += " with tarstream_output_spec"
		}
		d.Report(msg)
		report, err := fetcher.UploadArtefactsArchive(folder, compression, nil, outputSpec)
		if err != nil {
			d.Report("Error on upload the artefacts: " + err.Error())
			return err
		}
		for _, s := range report.Skipped {
			d.Report("Skipped unsafe entry " + s)
		}
		d.Report(fmt.Sprintf("Uploaded %d files (%d bytes), %d symlinks, %d filtered",
			report.Files, report.Bytes, report.Symlinks, report.Filtered))
		return nil
	}

	// WalkDir doesn't follow symlinks and UploadFile uploads them as
	// links: the content outside the artefacts directory is never read.
	err = filepath.WalkDir(folder, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}

		skipped := false
		if len(task_info.ArtefactPushFilters) > 0 {
			skipped = true
			// Check if artefacts match with filter
			for _, filter := range filterRegexp {
				if filter.MatchString(path) {
					skipped = false
					break
				}
			}
		}

		if skipped {
			d.Report("[Upload] File " + path + " filtered.")
			return nil
		}

		e := d.MottainaiClient.UploadFile(path, folder)
		if e != nil {
			d.Report(fmt.Sprintf("Error on upload file %s: ", path) + e.Error())
		}

		return e
	})

	if err != nil {
		d.MottainaiClient.FailTask(err.Error())
	}
	return err
}

func (d *TaskExecutor) Clean() error {
	if len(d.Context.SourceDir) > 0 {
		if err := os.RemoveAll(d.Context.SourceDir); err != nil {
			d.Report("Warn: (cleanup failed on " + d.Context.SourceDir + ") : " + err.Error())
		}
	}
	if len(d.Context.ArtefactDir) > 0 {
		if err := os.RemoveAll(d.Context.ArtefactDir); err != nil {
			d.Report("Warn: (cleanup failed on " + d.Context.ArtefactDir + ") : " + err.Error())
		}
	}
	if len(d.Context.EncStorageDir) > 0 {
		os.RemoveAll(d.Context.EncStorageDir)
		d.Context.EncStorageDir = ""
	}
	d.clearStorageKey()
	d.clearSecrets()
	if len(d.Context.StorageDir) > 0 {
		if err := os.RemoveAll(d.Context.StorageDir); err != nil {
			d.Report("Warn: (cleanup failed on " + d.Context.StorageDir + ") : " + err.Error())
		}
	}
	if len(d.Context.BuildDir) > 0 {
		if err := os.RemoveAll(d.Context.BuildDir); err != nil {
			d.Report("Warn: (cleanup failed on " + d.Context.BuildDir + ") : " + err.Error())
		}
	}
	if len(d.Context.RootTaskDir) > 0 {
		if err := os.RemoveAll(d.Context.RootTaskDir); err != nil {
			d.Report("Warn: (cleanup failed on " + d.Context.RootTaskDir + ") : " + err.Error())
		}
	}
	return nil
}

func (d *TaskExecutor) Fail(errstring string) {

	task_info, _ := tasks.FetchTask(d.MottainaiClient, d.Context.DocID)
	if task_info.Status != setting.TASK_STATE_ASK_STOP {
		d.MottainaiClient.FinishTask()
	} else {
		d.MottainaiClient.AbortTask()
	}
	d.MottainaiClient.ErrorTask()
}

func (d *TaskExecutor) Success(status int) {
	task_info, _ := tasks.FetchTask(d.MottainaiClient, d.Context.DocID)
	if task_info.Status == setting.TASK_STATE_ASK_STOP {
		d.MottainaiClient.AbortTask()
		return
	}

	if status != 0 {
		d.MottainaiClient.FailTask("Exited with " + strconv.Itoa(status))
	} else {
		d.MottainaiClient.SuccessTask()
	}

}

func (d *TaskExecutor) ExitStatus(i int) {
	d.MottainaiClient.SetTaskField("exit_status", strconv.Itoa(i))
}

func (d *TaskExecutor) Report(v ...interface{}) {
	msg := ""
	for idx, val := range v {
		if out, ok := val.(string); ok {
			if idx > 0 {
				msg += " " + string(out)
			} else {
				msg += string(out)
			}
		} else {
			fmt.Println("Error on convert interface to string for: ", val,
				reflect.TypeOf(val).String())
		}
	}
	msg += "\n"
	d.ReportRaw(msg)
}

func (d *TaskExecutor) ReportRaw(v ...interface{}) {
	msg := ""
	for idx, val := range v {
		if out, ok := val.(string); ok {
			d.MottainaiClient.AppendTaskOutput(out)
			if idx > 0 {
				msg += " " + string(out)
			} else {
				msg += string(out)
			}
		} else {
			fmt.Println("Error on convert interface to string for: ", val,
				reflect.TypeOf(val).String())
		}
	}
	if d.Context.StandardOutput {
		log.Print(d.MaskOutput(msg))
	}
}

func (d *TaskExecutor) Setup(docID string) error {
	var dir, artdir, storagetmp string

	// Handle Pre-execution task commands
	for _, k := range d.Config.GetAgent().PreTaskHookExec {
		d.Report("> Pre-Executing: " + k)
		args := strings.Split(k, " ")
		cmdName := args[0]
		out, stderr, err := utils.Cmd(cmdName, args[1:])
		if err != nil {
			d.Report("!! Error: " + err.Error() + ": " + stderr)
		}
		d.Report(out)
	}

	d.Context.DocID = docID
	fetcher := d.MottainaiClient
	d.MottainaiClient.SetUploadChunkSize(d.Config.GetAgent().UploadChunkSize)
	fetcher.Doc(docID)
	ID := utils.GenID()
	hostname := utils.Hostname()

	task_info, err := tasks.FetchTask(d.MottainaiClient, docID)
	if err != nil {
		return errors.Wrap(err, "Failed to fetch task")
	}

	if task_info.Working() {
		d.Report(">>> WARNING! <<<", ABORT_DUPLICATE_ERROR, ">> NODE <<", ID+" ( "+hostname+" ) ")
		return errors.New(ABORT_DUPLICATE_ERROR)
	}

	// Retrieve qid of the task queue
	// NOTE: maybe we can retrieve this directly in the task or passed in input
	qid, err := fetcher.QueueGetQid(task_info.Queue)
	if err != nil {
		d.Report(">>> ERROR! <<< Error on retrieve queue id")
		return err
	}

	d.Context.Qid = qid

	fetcher.SetupTask()
	d.Report("Node: " + ID + " ( " + hostname + " ) ")
	fetcher.RunTask()
	fetcher.QueueAddTaskInProgress(qid, task_info.ID)
	fetcher.QueueDelTaskInWaiting(qid, task_info.ID)
	d.Report("> Build started!\n")

	d.Context.RootTaskDir = path.Join(d.Config.GetAgent().BuildPath, task_info.ID)
	d.Context.TaskRelativeDir = task_info.Directory

	tmp_buildpath := path.Join(d.Context.RootTaskDir, "temp")
	dir = path.Join(tmp_buildpath, "root")
	if err := os.MkdirAll(dir, os.ModePerm); err != nil {
		return err
	}

	artdir = path.Join(tmp_buildpath, "artefact")
	if err := os.MkdirAll(artdir, os.ModePerm); err != nil {
		return err
	}

	storagetmp = path.Join(tmp_buildpath, "storage")
	if err := os.MkdirAll(storagetmp, os.ModePerm); err != nil {
		return err
	}

	d.Context.BuildDir = dir
	d.Context.ArtefactDir = artdir
	d.Context.StorageDir = storagetmp

	// Secrets (and source credentials) delivered with the session key
	// negotiated with the server: only in memory and tmpfs.
	if err := d.PrepareSecrets(&task_info); err != nil {
		d.Report("!! Error on prepare secrets: " + err.Error())
		return err
	}

	// Fetch git repo (for now only one supported) and checkout commit
	if len(task_info.Source) > 0 {
		d.Report("> Cloning git repo: " + task_info.Source + " in : " + tmp_buildpath)

		d.Context.SourceDir = path.Join(tmp_buildpath, "target_repo")
		if err := os.Mkdir(d.Context.SourceDir, os.ModePerm); err != nil {
			return err
		}

		opts := &git.CloneOptions{
			URL:      task_info.Source,
			Progress: d,
		}
		if task_info.Branch != "" && task_info.Commit == "" {
			opts.ReferenceName = plumbing.NewBranchReferenceName(task_info.Branch)
			opts.SingleBranch = true
		}
		gitCheck := os.Getenv("GIT_SSL_NO_VERIFY")
		if gitCheck != "" {
			opts.InsecureSkipTLS = true
		}

		if task_info.PrivKey != "" {

			// The credentials are delivered by the server with the
			// secrets of the task (privkey references a secret granted
			// to the project).
			v := d.gitAuthSecret()
			if v == nil {
				return errors.New("source credentials not delivered for secret " + task_info.PrivKey)
			}
			d.Report("Using the source credentials delivered with the secrets.")
			auth := string(v)

			if strings.HasPrefix(auth, "auth:") {
				d.Report("Found secret with auth prefix.")
				a := strings.TrimPrefix(auth, "auth:")
				data := strings.Split(a, ":")
				if len(data) != 2 {
					return errors.New("Invalid credentials")
				}
				opts.Auth = &http.BasicAuth{Username: data[0], Password: data[1]}

			} else {
				d.Report("Found private key for repository.")
				signer, err := ssh.ParsePrivateKey([]byte(auth))
				if err != nil {
					return err
				}
				sshAuth := &ssh2.PublicKeys{
					User:   "git",
					Signer: signer,
					// TODO: This could be avoid if we use a directory that
					// contains valid certificates. See if there is a way to
					// accept only valid certificate and/or configure this through
					// agent configuration option.
					HostKeyCallbackHelper: ssh2.HostKeyCallbackHelper{
						HostKeyCallback: ssh.InsecureIgnoreHostKey(),
					},
				}
				opts.Auth = sshAuth
			}
		}
		// TODO: This should go in a go routine and wait for ending
		r, err := git.PlainClone(d.Context.SourceDir, false, opts)
		if err != nil {
			return err
		}

		if len(task_info.Commit) > 0 {

			w, err := r.Worktree()
			if err != nil {
				return err
			}

			err = w.Checkout(&git.CheckoutOptions{
				Hash: plumbing.NewHash(task_info.Commit),
			})
			if err != nil {
				return err
			}

		}
	}

	//cwd, _ := os.Getwd()
	os.Chdir(d.Context.SourceDir)

	/*
		Setup completed create these paths:

		* d.Config.RootTaskDir = <AGENT_BUILD_PATH> + '/' + <TASK_ID>
		* tmp_buildpath = d.Config.RootTaskDir + '/temp'
		* dir = tmp_buildpath + '/root'
		* d.Config.ArtefactDir = tmp_buildpath + '/artefact'
		* d.Config.StorageDir = tmp_buildpath + '/storage'
		* d.Config.BuildDir = dir
		* d.Config.SourceDir = tmp_buildpath + '/target_repo' (only if Source is defined)

		Examples:

		RootTaskDir = /mottainai/build/12345678
		tmp_buildpath = /mottainai/build/12345678/temp
		dir = /mottainai/build/12345678/temp/root
		ArtefactDir = /mottainai/build/12345678/temp/artefact
		StorageDir = /mottainai/build/12345678/temp/storage
		BuildDir = /mottainai/build/12345678/temp/root
		SourceDir = /mottainai/build/12345678/temp/target_repo

	*/

	return nil
}

// Implement Write method as io.Writer
func (t *TaskExecutor) Write(p []byte) (int, error) {
	t.ReportRaw(string(p[0:len(p)]))
	return len(p), nil
}

func (t *TaskExecutor) Close() error {
	t.Report(">>>>> Execution completed")

	fetcher := t.MottainaiClient
	if t.Context.Qid != "" {
		_, err := fetcher.QueueDelTaskInProgress(t.Context.Qid, t.Context.DocID)
		return err
	}

	return nil
}

func (t *TaskExecutor) CreateSharedImageName(task *tasks.Task) (string, error) {
	var OriginalSharedName string
	image := task.Image

	u, err := url.Parse(task.Source)
	if err != nil {
		OriginalSharedName = image + task.Directory
	} else {
		OriginalSharedName = image + u.Path + task.Directory
	}

	return utils.StrictStrip(OriginalSharedName)
}
