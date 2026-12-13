/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package forgehooks

import (
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	"github.com/MottainaiCI/mottainai-server/pkg/orgmanager"

	logrus "github.com/sirupsen/logrus"

	logging "github.com/MottainaiCI/mottainai-server/pkg/logging"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	utils "github.com/MottainaiCI/mottainai-server/pkg/utils"
	mhook "github.com/MottainaiCI/mottainai-server/pkg/webhook"
	forge "github.com/MottainaiCI/mottainai-server/pkg/webhook/forge"

	"github.com/MottainaiCI/mottainai-server/pkg/context"
	database "github.com/MottainaiCI/mottainai-server/pkg/db"
	mottainai "github.com/MottainaiCI/mottainai-server/pkg/mottainai"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
	user "github.com/MottainaiCI/mottainai-server/pkg/user"
	echo "github.com/labstack/echo/v5"

	git "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	gith "github.com/go-git/go-git/v5/plumbing/transport/http"
	ssh2 "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"golang.org/x/crypto/ssh"
)

var (
	pendingDesc   = "Build in progress, please wait."
	noPermDesc    = "Insufficient permissions"
	successDesc   = "Build successful."
	failureDesc   = "Build failed."
	runningDesc   = "Build running."
	notfoundDesc  = "No mottainai file found on repo"
	task_file     = ".mottainai"
	pipeline_file = ".mottainai-pipeline"
)

// GitContext is the forge independent context of a webhook event.
type GitContext = forge.GitContext

// WebHookCallbacks is the interface used by the watcher to update
// the commit status of the events.
type WebHookCallbacks interface {
	SetFailureStatus(string)
	SetStatus(state forge.State, descr, targetUrl string)
	SetPendingStatus()
	LoadEventEnvs2Task(*tasks.Task)
	GetLogFields(string) logrus.Fields
}

// GitWebHook processes a webhook event of a git forge: it clones the
// repository, creates the task/pipeline and reports the commit status.
type GitWebHook struct {
	Context    *GitContext
	Forge      forge.Forge
	User       *user.User
	StoredUser *user.User
	Hook       *mhook.WebHook
	BuildPath  string
	Logger     *logging.Logger

	// Events of the integrations (SCM providers): the project and the
	// owner are resolved by the connection, the server clones with the
	// credentials of the provider and the agents with SourceRef (privkey
	// of the tasks).
	ProjectID     string
	PresetUser    *user.User
	CloneUser     string
	ClonePassword string
	SourceRef     string
}

func NewGitWebHook(f forge.Forge, ctx *GitContext, w *mhook.WebHook,
	u *user.User, buildPath string, l *logging.Logger) *GitWebHook {
	return &GitWebHook{
		Context:   ctx,
		Forge:     f,
		User:      u,
		Hook:      w,
		BuildPath: buildPath,
		Logger:    l,
	}
}

func (h *GitWebHook) GetContext() *GitContext   { return h.Context }
func (h *GitWebHook) GetForge() forge.Forge     { return h.Forge }
func (h *GitWebHook) GetHook() *mhook.WebHook   { return h.Hook }
func (h *GitWebHook) GetStoredUser() *user.User { return h.StoredUser }

func (h *GitWebHook) SetStatus(state forge.State, descr, targetUrl string) {
	err := h.Forge.SetStatus(h.Context, forge.NewStatus(state, descr, targetUrl))
	if err != nil && h.Logger != nil {
		fields := h.GetLogFields(err.Error())
		fields["status"] = string(state)
		h.Logger.WithFields(fields).Warn("Error on set commit status")
	}
}

func (h *GitWebHook) SetFailureStatus(errdescr string) {
	h.SetStatus(forge.StateError, errdescr, "")
}

func (h *GitWebHook) SetPendingStatus() {
	h.SetStatus(forge.StatePending, pendingDesc, "")
}

func (h *GitWebHook) LoadEventEnvs2Task(task *tasks.Task) {
	task.Environment = append(task.Environment, h.Context.Envs...)

	if h.Context.Title != "" {
		if task.Name == "" {
			task.Name = h.Context.Title
		} else {
			task.Name = fmt.Sprintf("%s - %s", task.Name, h.Context.Title)
		}
	}
}

func (h *GitWebHook) GetLogFields(err string) logrus.Fields {
	ans := logrus.Fields{
		"component": "webhook",
		"event":     fmt.Sprintf("%s_%s", h.Context.Forge, h.Context.KindEvent),
	}
	if h.Hook != nil {
		ans["wid"] = h.Hook.ID
	}
	if err != "" {
		ans["error"] = err
	}
	return ans
}

// HandleEvent processes the event and returns the id of the task and
// of the pipeline created.
func (h *GitWebHook) HandleEvent(m *mottainai.Mottainai, db *database.Database) (string, string) {
	var idTask, idPipeline string
	l := h.Logger

	err := h.CheckIfHookIsAdmit(db)
	if err != nil {
		l.WithFields(h.GetLogFields(err.Error())).Warn(
			fmt.Sprintf("Webhook event not admitted for user %s.", h.User.ID))
		return "", ""
	}

	err = h.PrepareGitDir(db)
	if err != nil {
		l.WithFields(h.GetLogFields(err.Error())).Error("Error while preparing git directory")
		return "", ""
	}
	defer os.RemoveAll(h.Context.Dir)

	// NOTE: the 'pending' status is sent with the link of the
	// task/pipeline when they are created. GitLab rejects a status equal
	// to the current one.
	t, err := h.GetHookTask(db)
	if err != nil {
		l.WithFields(h.GetLogFields(err.Error())).Error("Failed reading task")
		h.SetFailureStatus(err.Error())
		return "", ""
	}
	p, err := h.GetHookPipeline(db)
	if err != nil {
		l.WithFields(h.GetLogFields(err.Error())).Error("Failed reading pipeline")
		h.SetFailureStatus(err.Error())
		return "", ""
	}

	if t == nil && p == nil {
		l.WithFields(h.GetLogFields(notfoundDesc)).Warn("No task or pipeline found")
		h.SetFailureStatus(notfoundDesc)
		return "", ""
	}

	if t != nil {
		if idTask, err = h.CreateHookTask(m, db, t); err != nil {
			l.WithFields(h.GetLogFields(err.Error())).Error("Failed sending task")
		}
	}

	if p != nil {
		if idPipeline, err = h.CreateHookPipeline(m, db, p); err != nil {
			l.WithFields(h.GetLogFields(err.Error())).Error("Failed sending pipeline")
			h.SetFailureStatus(err.Error())
		}
	}

	return idTask, idPipeline
}

func (h *GitWebHook) CheckIfHookIsAdmit(db *database.Database) error {

	filtered, err := h.Context.IsEventFiltered(h.Hook.Filter)
	if err != nil {
		return err
	} else if filtered {
		return errors.New("Webhook filtered")
	}

	// Check setting if we have to process this.
	uuu, err := db.Driver.GetSettingByKey(setting.SYSTEM_WEBHOOK_ENABLED)
	if err == nil && !uuu.IsDisabled() && h.PresetUser != nil {
		// Integration: the owner is already resolved.
		h.StoredUser = h.PresetUser
		return nil
	}
	if err != nil || (err == nil && uuu.IsDisabled()) {
		var strerr string
		if err == nil {
			strerr = "Webhooks disabled"
			err = errors.New(strerr)
		} else {
			strerr = "Unexpected error on handle webhook"
		}
		h.SetFailureStatus(strerr)
		return err
	}

	uuu, err = db.Driver.GetSettingByKey(setting.SYSTEM_WEBHOOK_INTERNAL_ONLY)
	if err == nil && uuu.IsEnabled() && h.Context.Forge == forge.GitHub {
		// Only GitHub users are linked to the Mottainai users (OAuth).
		u, err := db.Driver.GetUserByIdentity("github", h.Context.User)
		if err != nil {
			h.SetFailureStatus(noPermDesc)
			return err
		}
		h.StoredUser = &u
	} else if err != nil {
		strerr := "Unexpected error on handle webhook"
		h.SetFailureStatus(strerr)
		return err
	} else {
		// TODO: Check in users the enabled repository hooks
		// Later, with organizations and projects will be easier to link them.
		h.StoredUser = h.User
	}

	return nil
}

func (h *GitWebHook) getCloneOptions(db *database.Database) (*git.CloneOptions, error) {
	opts := &git.CloneOptions{
		// By default for now I use HTTP Git URL.
		URL: h.Context.CloneHTTPUrl,
	}

	gitCheck := os.Getenv("GIT_SSL_NO_VERIFY")
	if gitCheck != "" {
		opts.InsecureSkipTLS = true
	}

	if h.ClonePassword != "" {
		opts.Auth = &gith.BasicAuth{Username: h.CloneUser, Password: h.ClonePassword}
		return opts, nil
	}
	if h.Hook.Auth == "" {
		return opts, nil
	}

	auth := h.Hook.Auth
	secret, err := db.Driver.GetSecret(h.Hook.Auth)
	if err == nil {
		auth = secret.Secret
	} else {
		secret, err := db.Driver.GetSecretByName(h.Hook.Auth)
		if err == nil {
			auth = secret.Secret
		}
	}

	if strings.HasPrefix(auth, "auth:") {
		a := strings.TrimPrefix(auth, "auth:")
		data := strings.SplitN(a, ":", 2)
		if len(data) != 2 {
			return nil, errors.New("Invalid credentials")
		}
		opts.Auth = &gith.BasicAuth{Username: data[0], Password: data[1]}

	} else {
		signer, err := ssh.ParsePrivateKey([]byte(auth))
		if err != nil {
			return nil, err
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

		// With credential I use SSH Repo url
		opts.URL = h.Context.CloneSSHUrl
		opts.Auth = sshAuth
	}

	return opts, nil
}

// checkoutPullRequest checkouts the head commit of the PR/MR. If the
// commit isn't available on the cloned repository (PR from a fork)
// the PR/MR ref is fetched from the remote.
func (h *GitWebHook) checkoutPullRequest(r *git.Repository, opts *git.CloneOptions) error {
	ctx := h.Context
	if ctx.Commit != "" {
		if _, err := r.CommitObject(plumbing.NewHash(ctx.Commit)); err == nil {
			return utils.GitCheckoutCommit(r, ctx.Commit)
		}
	}

	var refspec string
	if ctx.KindEvent == forge.EventMergeRequest {
		refspec = fmt.Sprintf("+refs/merge-requests/%s/head:refs/remotes/origin/mr/%s",
			ctx.Checkout, ctx.Checkout)
	} else {
		refspec = fmt.Sprintf("+refs/pull/%s/head:refs/remotes/origin/pr/%s",
			ctx.Checkout, ctx.Checkout)
	}

	err := r.Fetch(&git.FetchOptions{
		RemoteName:      "origin",
		RefSpecs:        []gitconfig.RefSpec{gitconfig.RefSpec(refspec)},
		Auth:            opts.Auth,
		InsecureSkipTLS: opts.InsecureSkipTLS,
	})
	if err != nil && err != git.NoErrAlreadyUpToDate {
		return err
	}

	if ctx.Commit != "" {
		return utils.GitCheckoutCommit(r, ctx.Commit)
	}

	ref, err := r.Reference(plumbing.ReferenceName(
		strings.Split(refspec, ":")[1]), true)
	if err != nil {
		return err
	}
	return utils.GitCheckoutCommit(r, ref.Hash().String())
}

func (h *GitWebHook) PrepareGitDir(db *database.Database) error {
	err := os.MkdirAll(path.Join(h.BuildPath, "webhook_fetch", h.Context.Repo), os.ModePerm)
	if err != nil {
		err = errors.New("Failed creating webhook_fetch temp dir (Set your buildpath): " + err.Error())
		return err
	}

	h.Context.Dir, err = os.MkdirTemp(
		path.Join(h.BuildPath, "webhook_fetch", h.Context.Repo),
		h.Context.Repo,
	)
	if err != nil {
		err = errors.New(fmt.Sprintf(
			"Failed creating tempdir %s: %s",
			path.Join(h.BuildPath, "webhook_fetch", h.Context.Repo),
			err.Error()))
		return err
	}

	opts, err := h.getCloneOptions(db)
	if err != nil {
		os.RemoveAll(h.Context.Dir)
		h.SetFailureStatus(err.Error())
		return err
	}

	r, err := git.PlainClone(h.Context.Dir, false, opts)
	if err != nil {
		os.RemoveAll(h.Context.Dir)
		err = errors.New("Failed cloning repo: " + opts.URL + " " + h.Context.Dir + " " + err.Error())
		h.SetFailureStatus(err.Error())
		return err
	}

	if h.Context.IsPullRequest() {
		err = h.checkoutPullRequest(r, opts)
	} else if h.Context.KindEvent == forge.EventIssue {
		// Issues are processed on the default branch (already cloned).
		err = nil
	} else {
		err = utils.GitCheckoutCommit(r, h.Context.Checkout)
	}
	if err != nil {
		os.RemoveAll(h.Context.Dir)
		err = errors.New("Failed checkout repo: " + err.Error())
		h.SetFailureStatus(err.Error())
		return err
	}

	return nil
}

// GetHookTask returns the task to execute or nil if the webhook and
// the repository don't define a task.
func (h *GitWebHook) GetHookTask(db *database.Database) (*tasks.Task, error) {
	var t *tasks.Task
	var err error

	if h.Hook.HasTask() {
		t, err = h.Hook.ReadTask()
		if err != nil {
			return nil, err
		}
	} else if exists, _ := utils.Exists(path.Join(h.Context.Dir, task_file+".json")); exists {
		t, err = tasks.FromFile(path.Join(h.Context.Dir, task_file+".json"))
		if err != nil {
			return nil, err
		}
	} else if exists, _ := utils.Exists(path.Join(h.Context.Dir, task_file+".yaml")); exists {
		t, err = tasks.FromYamlFile(path.Join(h.Context.Dir, task_file+".yaml"))
		if err != nil {
			return nil, err
		}
	}

	if t == nil {
		return nil, nil
	}

	t.Owner = h.StoredUser.ID
	t.Source = h.Context.UserRepo
	t.Commit = h.Context.Commit
	if h.SourceRef != "" && t.PrivKey == "" {
		t.PrivKey = h.SourceRef
	}
	t.Queue = QueueSetting(db)
	// The project is decided by the server, never by the repository.
	t.ProjectID = h.hookProject(db)
	t.CreatedTime = time.Now().Format("20060102150405")

	return t, nil
}

// GetHookPipeline returns the pipeline to execute or nil if the webhook
// and the repository don't define a pipeline.
func (h *GitWebHook) GetHookPipeline(db *database.Database) (*tasks.Pipeline, error) {
	var t *tasks.Pipeline
	var err error

	if h.Hook.HasPipeline() {
		t, err = h.Hook.ReadPipeline()
		if err != nil {
			return nil, err
		}
	} else if exists, _ := utils.Exists(path.Join(h.Context.Dir, pipeline_file+".json")); exists {
		t, err = tasks.PipelineFromJsonFile(path.Join(h.Context.Dir, pipeline_file+".json"))
		if err != nil {
			return nil, err
		}
	} else if exists, _ := utils.Exists(path.Join(h.Context.Dir, pipeline_file+".yaml")); exists {
		t, err = tasks.PipelineFromYamlFile(path.Join(h.Context.Dir, pipeline_file+".yaml"))
		if err != nil {
			return nil, err
		}
	}

	if t == nil {
		return nil, nil
	}

	t.Owner = h.StoredUser.ID
	t.Queue = QueueSetting(db)
	t.CreatedTime = time.Now().Format("20060102150405")
	// The project is decided by the server, never by the repository.
	t.ProjectID = h.hookProject(db)

	return t, nil
}

// hookProject returns the id of the project that links the webhook or
// an empty string.
func (h *GitWebHook) hookProject(db *database.Database) string {
	if h.ProjectID != "" {
		return h.ProjectID
	}
	if h.Hook == nil || h.Hook.ID == "" {
		return ""
	}
	for _, p := range db.Driver.AllProjects() {
		for _, w := range p.Webhooks {
			if w == h.Hook.ID {
				return p.ID
			}
		}
	}
	return ""
}

func (h *GitWebHook) watcherKey(eType string) string {
	return h.Context.Forge + "-" + h.Context.Uid + "-" + eType
}

func (h *GitWebHook) CreateHookTask(m *mottainai.Mottainai, db *database.Database, t *tasks.Task) (string, error) {
	h.LoadEventEnvs2Task(t)

	// The namespaces and the storages of the task are resolved with the
	// permissions of the owner of the webhook.
	if err := m.Manager().ResolveTaskResources(orgmanager.Actor{ID: t.Owner}, t); err != nil {
		h.SetFailureStatus(err.Error())
		return "", err
	}
	if err := m.CreateTask(t); err != nil {
		h.SetFailureStatus(err.Error())
		return "", err
	}
	docID := t.ID

	m.SendTask(docID)

	url := m.Config.GetWeb().BuildAbsURL("/tasks/display/" + docID)

	// Create the 'pending' status with the link to the task
	h.SetStatus(forge.StatePending, pendingDesc, url)

	if w := watcherOf(m); w != nil {
		w.Add(h.watcherKey("task"), NewWatcherEvent("task", docID, h))
	}

	return docID, nil
}

func (h *GitWebHook) CreateHookPipeline(m *mottainai.Mottainai, db *database.Database, t *tasks.Pipeline) (string, error) {
	for i, p := range t.Tasks { // Duplicated in API.
		if h.Context.IsPullRequest() {
			// do not allow automatic tag from PR
			p.TagNamespace = ""
			p.Storage = ""
			p.Binds = []string{}
			p.RootTask = ""
		}
		p.Owner = h.StoredUser.ID
		p.ProjectID = t.ProjectID
		p.Source = h.Context.UserRepo
		p.Commit = h.Context.Commit
		if h.SourceRef != "" && p.PrivKey == "" {
			p.PrivKey = h.SourceRef
		}
		p.Status = setting.TASK_STATE_WAIT

		h.LoadEventEnvs2Task(&p)

		if err := m.Manager().ResolveTaskResources(orgmanager.Actor{ID: p.Owner}, &p); err != nil {
			return "", err
		}
		if err := m.CreateTask(&p); err != nil {
			return "", err
		}
		t.Tasks[i] = p
	}

	docID, err := db.Driver.CreatePipeline(t.ToMap(false))
	if err != nil {
		return "", err
	}

	fields := h.GetLogFields("")
	fields["pipeline_id"] = docID
	h.Logger.WithFields(fields).Debug("Sending pipeline")

	_, err = m.ProcessPipeline(docID)
	if err != nil {
		fields["error"] = err.Error()
		h.Logger.WithFields(fields).Error("While sending")
		return "", err
	}

	url := m.Config.GetWeb().BuildAbsURL("/pipeline/" + docID)

	// Create the 'pending' status with the link to the pipeline
	h.SetStatus(forge.StatePending, pendingDesc, url)

	if w := watcherOf(m); w != nil {
		w.Add(h.watcherKey("pipeline"), NewWatcherEvent("pipeline", docID, h))
	}

	return docID, nil
}

func RequiresWebHookSetting(c *context.Context, db *database.Database) error {
	// Check setting if we have to process this.
	uuu, err := db.Driver.GetSettingByKey(setting.SYSTEM_WEBHOOK_ENABLED)
	if err == nil {
		if uuu.IsDisabled() {
			err = errors.New("Webhook integration disabled")
			c.ServerError("Webhook integration disabled", err)
			return err
		}
	}
	return nil
}

// requiresWebHook is the middleware that rejects the requests when the
// webhooks are disabled.
func requiresWebHook(next echo.HandlerFunc) echo.HandlerFunc {
	return func(ec *echo.Context) error {
		c := context.FromEcho(ec)
		if err := RequiresWebHookSetting(c, c.DB()); err != nil {
			return nil
		}
		return next(ec)
	}
}

func QueueSetting(db *database.Database) string {
	uuu, err := db.Driver.GetSettingByKey(setting.SYSTEM_WEBHOOK_DEFAULT_QUEUE)
	if err != nil {
		return "default_webhooks"
	}
	return uuu.Value
}

// InitWebHooks registers the webhook routes of all the supported
// forges (/api/v1/hooks/:uid/{github,gitlab,gitea,forgejo}) and the
// watcher that updates the commit statuses.
func InitWebHooks(h *api.Handler) error {
	m := h.Core
	// Registry of the forges used by the handlers.
	mottainai.SetupWebHook(m)

	for _, t := range forge.Types() {
		h.App.POST(HookPath(":uid", t), NewForgeHandler(m, t), requiresWebHook)
	}
	// Events of the integrations (SCM providers) of the organizations.
	v1.Schema.GetIntegrationRoute("webhook").ToEcho(h.App,
		context.V(NewIntegrationHandler(m)), requiresWebHook)
	return SetupGlobalWatcher(m)
}

// HookPath returns the path of the webhook of an user for a forge.
func HookPath(uid, forgeType string) string {
	return v1.Prefix + "/hooks/" + uid + "/" + forgeType
}
