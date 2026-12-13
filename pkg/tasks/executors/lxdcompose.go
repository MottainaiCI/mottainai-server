/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	repository "github.com/MottainaiCI/mottainai-server/pkg/repository"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

const (
	// Default image of the lxd-compose tasks.
	LxdComposeDefaultImage = "quay.io/mottainaici/lxd-compose:latest"
	// Default config file of lxd-compose (relative to the task directory).
	lxdComposeDefaultConfig = ".lxd-compose.yml"
)

// LxdComposeExecutor executes the IaC actions of lxd-compose (task type
// lxd-compose) on the environments of the repository checked out by the
// setup: the lxd-compose CLI runs in a container of the lxd-compose image
// (task image) with the checkout mounted and the LXD client config of the
// agent (agent.lxd_config_dir) mounted read-only. The CLI never runs on
// the agent host: the hooks of the host node of lxd-compose run in the
// container.
type LxdComposeExecutor struct {
	*DockerExecutor
}

func NewLxdComposeExecutor(c *setting.Config) *LxdComposeExecutor {
	return &LxdComposeExecutor{NewDockerExecutor(c)}
}

// composeOptions are the properties of the lxd-compose/ssh-compose tasks.
type composeOptions struct {
	Project string
	// Config file (relative to the task directory).
	Config string
	// EnvDir replaces the env_dirs of the config (property environment
	// with a directory), VarsFile is an additional envs vars file of the
	// project (property environment with a file).
	EnvDir   string
	VarsFile string
	Groups   []string
	// Remote of ssh-compose (render env "remote").
	Remote string
}

// parseComposeOptions reads the properties project, config, environment
// and group (comma separated). isDir tells if a path relative to the task
// directory is a directory.
func parseComposeOptions(task *tasks.Task, defConfig string, isDir func(string) bool) (*composeOptions, error) {
	o := &composeOptions{Project: strings.TrimSpace(task.Property("project"))}
	if strings.HasPrefix(o.Project, "-") {
		return nil, fmt.Errorf("invalid project %q", o.Project)
	}
	cfg := task.Property("config")
	if strings.TrimSpace(cfg) == "" {
		cfg = defConfig
	}
	var err error
	if o.Config, err = repoRelPath("config", cfg); err != nil {
		return nil, err
	}
	env, err := repoRelPath("environment", task.Property("environment"))
	if err != nil {
		return nil, err
	}
	if env != "" {
		if isDir(env) {
			o.EnvDir = env
		} else {
			o.VarsFile = env
		}
	}
	for _, g := range splitList(task.Property("group")) {
		if strings.HasPrefix(g, "-") {
			return nil, fmt.Errorf("invalid group %q", g)
		}
		o.Groups = append(o.Groups, g)
	}
	return o, nil
}

func (o *composeOptions) groupArgs() []string {
	ans := []string{}
	for _, g := range o.Groups {
		ans = append(ans, "--enable-group", g)
	}
	return ans
}

func (o *composeOptions) needProject(action string) error {
	if o.Project == "" {
		return fmt.Errorf("the action %s requires the property project", action)
	}
	return nil
}

// lxdComposeArgs returns the arguments of lxd-compose for the action.
// lxdConfDir is the LXD config directory of the agent (optional).
//
//	apply:    apply <project> [--enable-group g]... [--vars-file f]
//	deploy:   apply <project> --upgrade [...]  (upgrade of the existing nodes)
//	destroy:  destroy <project> [--enable-group g]...
//	validate: validate
func lxdComposeArgs(action string, o *composeOptions, lxdConfDir string) ([]string, error) {
	var args []string
	switch action {
	case "apply", "deploy":
		if err := o.needProject(action); err != nil {
			return nil, err
		}
		args = append([]string{"apply", o.Project}, o.groupArgs()...)
		if action == "deploy" {
			args = append(args, "--upgrade")
		}
		if o.VarsFile != "" {
			args = append(args, "--vars-file", o.VarsFile)
		}
	case "destroy":
		if err := o.needProject(action); err != nil {
			return nil, err
		}
		args = append([]string{"destroy", o.Project}, o.groupArgs()...)
	case "validate":
		args = []string{"validate"}
	default:
		return nil, fmt.Errorf("action %q not supported by lxd-compose", action)
	}
	return append(args, lxdComposeCommonArgs(o, lxdConfDir)...), nil
}

func lxdComposeCommonArgs(o *composeOptions, lxdConfDir string) []string {
	args := []string{"-c", o.Config}
	if lxdConfDir != "" {
		args = append(args, "--lxd-config-dir", lxdConfDir)
	}
	return args
}

// composeGroups decodes the output of `group list <project> --json` of
// lxd-compose/ssh-compose: the nodes of the groups (selected groups only
// when groups isn't empty) become the resources of the state. The
// provider is the connection of the group (lxd-compose) or the endpoint
// of the node (ssh-compose).
func composeGroups(data []byte, project, nodeType string, groups []string) ([]repository.Resource, map[string]int, error) {
	var list []struct {
		Name       string `json:"name"`
		Connection string `json:"connection"`
		Nodes      []struct {
			Name     string `json:"name"`
			Endpoint string `json:"endpoint"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, nil, err
	}
	sel := map[string]bool{}
	for _, g := range groups {
		sel[g] = true
	}
	ans := []repository.Resource{}
	ng := 0
	for _, g := range list {
		if len(sel) > 0 && !sel[g.Name] {
			continue
		}
		ng++
		for _, n := range g.Nodes {
			provider := g.Connection
			if n.Endpoint != "" {
				provider = n.Endpoint
			}
			ans = append(ans, repository.Resource{
				Address:  project + "/" + g.Name + "/" + n.Name,
				Type:     nodeType,
				Name:     n.Name,
				Provider: provider,
				Mode:     "managed",
			})
		}
	}
	sort.Slice(ans, func(i, j int) bool { return ans[i].Address < ans[j].Address })
	return ans, map[string]int{"groups": ng, "nodes": len(ans)}, nil
}

// composeSpec describes a compose tool (lxd-compose, ssh-compose).
type composeSpec struct {
	Tool          string
	Binary        string
	DefaultImage  string
	DefaultConfig string
	NodeType      string
	// Prepare validates the options and returns the binds and the env
	// of the containers.
	Prepare func(task *tasks.Task, o *composeOptions, action string) ([]string, map[string]string, error)
	// Args returns the arguments of the action and GroupArgs the
	// arguments of the list of the groups of the project.
	Args      func(action string, o *composeOptions) ([]string, error)
	GroupArgs func(o *composeOptions) []string
}

// runCompose executes the action of a compose tool and registers events,
// report (the output of the command) and state (nodes of the project).
func (d *DockerExecutor) runCompose(docID string, spec composeSpec) (int, error) {
	task, err := tasks.FetchTask(d.MottainaiClient, docID)
	if err != nil {
		return 1, err
	}
	rep := newRepoReporter(d.TaskExecutor, &task, spec.Tool)

	action, err := actionOf(&task, spec.Tool)
	if err != nil {
		return rep.Fail(d.TaskExecutor, "invalid action", err)
	}
	rep.action = action
	if d.Context.SourceDir == "" {
		return rep.Fail(d.TaskExecutor, "invalid task", errors.New("the task has no source repository"))
	}
	taskDir := filepath.Join(d.Context.SourceDir, task.Directory)
	o, err := parseComposeOptions(&task, spec.DefaultConfig, func(p string) bool {
		st, err := os.Stat(filepath.Join(taskDir, p))
		return err == nil && st.IsDir()
	})
	if err != nil {
		return rep.Fail(d.TaskExecutor, "invalid properties", err)
	}
	binds, env, err := spec.Prepare(&task, o, action)
	if err != nil {
		return rep.Fail(d.TaskExecutor, "error on setup "+spec.Tool, err)
	}
	args, err := spec.Args(action, o)
	if err != nil {
		return rep.Fail(d.TaskExecutor, "invalid properties", err)
	}
	image := task.Image
	if image == "" {
		image = spec.DefaultImage
	}

	rep.Event(repository.EventStarted, spec.Tool+" "+action+" started",
		map[string]interface{}{"image": image, "project": o.Project, "groups": strings.Join(o.Groups, ",")})
	d.Context.Report(d)

	sess, err := d.newIaCSession(&task, image, []string{spec.Binary}, binds, env)
	if err != nil {
		return rep.Fail(d.TaskExecutor, "error on setup "+spec.Tool, err)
	}
	defer sess.Close()

	r, actionErr := sess.RunChecked(iacStep{Args: args})
	if res, serr, ok := stopResult(actionErr); ok {
		return res, serr
	}
	text := ""
	if r != nil {
		text = r.Text
	}

	st := iacState{Status: repository.StateSuccess, Commit: checkoutCommit(d.Context.SourceDir)}
	if actionErr != nil {
		st.Status = repository.StateFailed
	}
	// The nodes of the project (only the definitions: the command doesn't
	// connect to the remotes).
	if o.Project != "" {
		switch {
		case action == "destroy" && actionErr == nil:
			st.Resources = []repository.Resource{}
		default:
			gr, err := sess.RunChecked(iacStep{Args: spec.GroupArgs(o), Quiet: true})
			if res, serr, ok := stopResult(err); ok {
				return res, serr
			}
			if err != nil {
				d.Report("Warn: error on read the groups of the project: " + err.Error())
			} else if res, sum, err := composeGroups(gr.Stdout, o.Project, spec.NodeType, o.Groups); err != nil {
				d.Report("Warn: error on parse the groups of the project: " + err.Error())
			} else {
				st.Resources, st.Summary = res, sum
			}
		}
	}

	if text != "" {
		rep.Report("text", st.Summary, text)
	}
	rep.State(st)

	if actionErr != nil {
		rep.Event(repository.EventFailed, spec.Tool+" "+action+" failed: "+actionErr.Error(), nil)
		d.Report("Error: " + actionErr.Error())
		return exitCode(actionErr), errIfNotExit(actionErr)
	}
	rep.Event(repository.EventCompleted, spec.Tool+" "+action+" completed", summaryData(st.Summary))
	return 0, nil
}

// composeEnv returns the env of the lxd-compose/ssh-compose containers
// (prefix: LXD_COMPOSE, SSH_COMPOSE).
func composeEnv(prefix string, o *composeOptions) map[string]string {
	env := map[string]string{
		prefix + "_LOGGING__COLOR":        "false",
		prefix + "_LOGGING__ENABLE_EMOJI": "false",
	}
	if o.EnvDir != "" {
		// env_dirs of the config replaced by the environment directory.
		env[prefix+"_ENV_DIRS"] = o.EnvDir
	}
	return env
}

func (e *LxdComposeExecutor) Play(docID string) (int, error) {
	lxdConfDir := filepath.Clean(e.Config.GetAgent().LxdConfigDir)
	if e.Config.GetAgent().LxdConfigDir == "" {
		lxdConfDir = ""
	}
	return e.runCompose(docID, composeSpec{
		Tool:          repository.ToolLxdCompose,
		Binary:        "lxd-compose",
		DefaultImage:  LxdComposeDefaultImage,
		DefaultConfig: lxdComposeDefaultConfig,
		NodeType:      "lxd-node",
		Prepare: func(task *tasks.Task, o *composeOptions, action string) ([]string, map[string]string, error) {
			binds := []string{}
			if lxdConfDir != "" {
				// The LXD client config (remotes and certificates) at
				// the same path of the agent, read-only.
				binds = append(binds, lxdConfDir+":"+lxdConfDir+":ro")
			} else if action != "validate" {
				e.Report("Warn: agent.lxd_config_dir not set: the LXD remotes of the agent aren't available")
			}
			if o.VarsFile != "" && action != "apply" && action != "deploy" {
				e.Report("Warn: the environment file " + o.VarsFile + " is used only by apply/deploy")
			}
			return binds, composeEnv("LXD_COMPOSE", o), nil
		},
		Args: func(action string, o *composeOptions) ([]string, error) {
			return lxdComposeArgs(action, o, lxdConfDir)
		},
		GroupArgs: func(o *composeOptions) []string {
			return append([]string{"group", "list", o.Project, "--json"}, lxdComposeCommonArgs(o, lxdConfDir)...)
		},
	})
}
