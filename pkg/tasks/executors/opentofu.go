/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	repository "github.com/MottainaiCI/mottainai-server/pkg/repository"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	tasks "github.com/MottainaiCI/mottainai-server/pkg/tasks"
)

const (
	// Default image of the opentofu tasks.
	OpenTofuDefaultImage = "ghcr.io/opentofu/opentofu:1.9"
	// Plan file written in the module directory by the plan action.
	tofuPlanFile = ".mottainai-tfplan"
)

// OpenTofuExecutor executes the IaC actions of opentofu (task type
// opentofu) on the module of the repository checked out by the setup
// (task directory): every tofu command runs in a container of the
// opentofu image (task image) with the checkout mounted, like the docker
// executor. The plan, the outputs and the resources of the state are
// registered on the repository of the task.
type OpenTofuExecutor struct {
	*DockerExecutor
}

func NewOpenTofuExecutor(c *setting.Config) *OpenTofuExecutor {
	return &OpenTofuExecutor{NewDockerExecutor(c)}
}

// tofuOptions are the properties of the task used by opentofu.
type tofuOptions struct {
	Workspace string
	VarFiles  []string
	Vars      []string // "k=v"
}

// parseTofuOptions reads the properties workspace, var_file (comma
// separated list of files relative to the module) and vars ("k=v,k2=v2").
func parseTofuOptions(task *tasks.Task) (*tofuOptions, error) {
	o := &tofuOptions{Workspace: strings.TrimSpace(task.Property("workspace"))}
	if o.Workspace != "" && !regexp.MustCompile(`^[A-Za-z0-9_.-]{1,90}$`).MatchString(o.Workspace) {
		return nil, fmt.Errorf("invalid workspace %q", o.Workspace)
	}
	for _, f := range splitList(task.Property("var_file")) {
		p, err := repoRelPath("var_file", f)
		if err != nil {
			return nil, err
		}
		o.VarFiles = append(o.VarFiles, p)
	}
	for _, kv := range splitList(task.Property("vars")) {
		k, v, ok := strings.Cut(kv, "=")
		k = strings.TrimSpace(k)
		if !ok || !iacVarNameRegex.MatchString(k) {
			return nil, fmt.Errorf("invalid variable %q in vars (k=v,k2=v2)", k)
		}
		o.Vars = append(o.Vars, k+"="+v)
	}
	return o, nil
}

// varArgs returns the variables options of plan/apply/destroy.
func (o *tofuOptions) varArgs() []string {
	ans := []string{}
	for _, f := range o.VarFiles {
		ans = append(ans, "-var-file="+f)
	}
	for _, v := range o.Vars {
		ans = append(ans, "-var", v)
	}
	return ans
}

// tofuActionSteps returns the commands of the action (after init and
// workspace selection).
func tofuActionSteps(action string, o *tofuOptions) []iacStep {
	switch action {
	case "plan":
		return []iacStep{
			{Args: append([]string{"plan", "-input=false", "-no-color", "-out=" + tofuPlanFile}, o.varArgs()...)},
		}
	case "apply":
		return []iacStep{
			{Args: append([]string{"apply", "-input=false", "-no-color", "-auto-approve"}, o.varArgs()...)},
		}
	case "destroy":
		return []iacStep{
			{Args: append([]string{"destroy", "-input=false", "-no-color", "-auto-approve"}, o.varArgs()...)},
		}
	}
	// output: only the collection of the outputs.
	return nil
}

// tofuInitSteps returns init and the workspace selection.
func tofuInitSteps(o *tofuOptions) []iacStep {
	steps := []iacStep{{Args: []string{"init", "-input=false", "-no-color"}}}
	if o.Workspace != "" {
		steps = append(steps, iacStep{Args: []string{"workspace", "select", "-or-create=true", o.Workspace}})
	}
	return steps
}

// tofuPlanSummary counts the changes of a JSON plan (tofu show -json
// <plan>) like the summary of tofu: a replace is an add and a destroy.
func tofuPlanSummary(data []byte) (map[string]int, error) {
	var plan struct {
		ResourceChanges []struct {
			Change struct {
				Actions []string `json:"actions"`
			} `json:"change"`
		} `json:"resource_changes"`
	}
	if err := json.Unmarshal(data, &plan); err != nil {
		return nil, err
	}
	sum := map[string]int{"add": 0, "change": 0, "destroy": 0}
	for _, rc := range plan.ResourceChanges {
		for _, a := range rc.Change.Actions {
			switch a {
			case "create":
				sum["add"]++
			case "update":
				sum["change"]++
			case "delete":
				sum["destroy"]++
			}
		}
	}
	return sum, nil
}

var (
	tofuApplyRegex   = regexp.MustCompile(`Apply complete! Resources: (\d+) added, (\d+) changed, (\d+) destroyed`)
	tofuDestroyRegex = regexp.MustCompile(`Destroy complete! Resources: (\d+) destroyed`)
)

// tofuApplySummary parses the summary line of apply/destroy (nil if not
// found).
func tofuApplySummary(text string) map[string]int {
	atoi := func(s string) int { n, _ := strconv.Atoi(s); return n }
	if m := tofuApplyRegex.FindAllStringSubmatch(text, -1); len(m) > 0 {
		l := m[len(m)-1]
		return map[string]int{"add": atoi(l[1]), "change": atoi(l[2]), "destroy": atoi(l[3])}
	}
	if m := tofuDestroyRegex.FindAllStringSubmatch(text, -1); len(m) > 0 {
		l := m[len(m)-1]
		return map[string]int{"add": 0, "change": 0, "destroy": atoi(l[1])}
	}
	return nil
}

// tofuOutputs converts tofu output -json: name -> value, the sensitive
// values redacted.
func tofuOutputs(data []byte) (map[string]interface{}, error) {
	var outs map[string]struct {
		Sensitive bool        `json:"sensitive"`
		Value     interface{} `json:"value"`
	}
	if err := json.Unmarshal(data, &outs); err != nil {
		return nil, err
	}
	ans := map[string]interface{}{}
	for k, o := range outs {
		if o.Sensitive {
			ans[k] = iacRedacted
		} else {
			ans[k] = o.Value
		}
	}
	return ans, nil
}

// tofuResources returns the resources of the state (tofu show -json),
// child modules included, sorted by address.
func tofuResources(data []byte) ([]repository.Resource, error) {
	type res struct {
		Address  string `json:"address"`
		Mode     string `json:"mode"`
		Type     string `json:"type"`
		Name     string `json:"name"`
		Provider string `json:"provider_name"`
	}
	type module struct {
		Resources    []res    `json:"resources"`
		ChildModules []module `json:"child_modules"`
	}
	var st struct {
		Values *struct {
			RootModule module `json:"root_module"`
		} `json:"values"`
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, err
	}
	ans := []repository.Resource{}
	if st.Values == nil {
		return ans, nil
	}
	var walk func(m module)
	walk = func(m module) {
		for _, r := range m.Resources {
			ans = append(ans, repository.Resource{Address: r.Address, Type: r.Type, Name: r.Name,
				Provider: r.Provider, Mode: r.Mode})
		}
		for _, c := range m.ChildModules {
			walk(c)
		}
	}
	walk(st.Values.RootModule)
	sort.Slice(ans, func(i, j int) bool { return ans[i].Address < ans[j].Address })
	return ans, nil
}

func (e *OpenTofuExecutor) Play(docID string) (int, error) {
	task, err := tasks.FetchTask(e.MottainaiClient, docID)
	if err != nil {
		return 1, err
	}
	rep := newRepoReporter(e.TaskExecutor, &task, repository.ToolOpenTofu)

	action, err := actionOf(&task, repository.ToolOpenTofu)
	if err != nil {
		return rep.Fail(e.TaskExecutor, "invalid action", err)
	}
	rep.action = action
	opts, err := parseTofuOptions(&task)
	if err != nil {
		return rep.Fail(e.TaskExecutor, "invalid properties", err)
	}
	image := task.Image
	if image == "" {
		image = OpenTofuDefaultImage
	}

	rep.Event(repository.EventStarted, "opentofu "+action+" started",
		map[string]interface{}{"image": image, "workspace": opts.Workspace})
	e.Context.Report(e)

	// TF_IN_AUTOMATION reduces the output about the next commands.
	sess, err := e.newIaCSession(&task, image, []string{"tofu"}, nil,
		map[string]string{"TF_IN_AUTOMATION": "1"})
	if err != nil {
		return rep.Fail(e.TaskExecutor, "error on setup opentofu", err)
	}
	defer sess.Close()

	for _, s := range tofuInitSteps(opts) {
		if _, err := sess.RunChecked(s); err != nil {
			if res, serr, ok := stopResult(err); ok {
				return res, serr
			}
			rep.Fail(e.TaskExecutor, "opentofu "+s.Args[0]+" failed", err)
			return exitCode(err), errIfNotExit(err)
		}
	}
	rep.Event(repository.EventProgress, "opentofu init completed", nil)

	// The action.
	var actionErr error
	var summary map[string]int
	text := ""
	for _, s := range tofuActionSteps(action, opts) {
		r, err := sess.RunChecked(s)
		if r != nil {
			text += r.Text
		}
		if err != nil {
			actionErr = err
			break
		}
	}
	if res, serr, ok := stopResult(actionErr); ok {
		return res, serr
	}

	// collect runs a quiet step: the stop of the task is returned, the
	// other errors are only logged.
	collect := func(what string, args ...string) (*iacResult, error) {
		r, err := sess.RunChecked(iacStep{Args: args, Quiet: true})
		if _, _, ok := stopResult(err); ok {
			return nil, err
		}
		if err != nil {
			e.Report("Warn: error on read the " + what + ": " + err.Error())
			return nil, nil
		}
		return r, nil
	}

	switch {
	case actionErr == nil && action == "plan":
		r, err := collect("JSON plan", "show", "-json", "-no-color", tofuPlanFile)
		if err != nil {
			res, serr, _ := stopResult(err)
			return res, serr
		}
		if r != nil {
			if summary, err = tofuPlanSummary(r.Stdout); err != nil {
				e.Report("Warn: error on parse the JSON plan: " + err.Error())
			}
		}
	case action == "apply" || action == "destroy":
		summary = tofuApplySummary(text)
	}

	// Outputs and resources of the state (also after a failed apply: the
	// state could be partially updated).
	st := iacState{Status: repository.StateSuccess, Commit: checkoutCommit(e.Context.SourceDir), Summary: summary}
	if actionErr != nil {
		st.Status = repository.StateFailed
	}
	r, err := collect("outputs", "output", "-json", "-no-color")
	if err != nil {
		res, serr, _ := stopResult(err)
		return res, serr
	}
	if r != nil {
		if st.Outputs, err = tofuOutputs(r.Stdout); err != nil {
			e.Report("Warn: error on parse the outputs: " + err.Error())
		}
	}
	r, err = collect("state", "show", "-json", "-no-color")
	if err != nil {
		res, serr, _ := stopResult(err)
		return res, serr
	}
	if r != nil {
		if r.Truncated {
			e.Report("Warn: the state is too big: resources not registered")
		} else if st.Resources, err = tofuResources(r.Stdout); err != nil {
			e.Report("Warn: error on parse the state: " + err.Error())
		}
	}

	reportFormat, reportContent := "text", text
	if action == "output" {
		reportFormat = "json"
		data, _ := json.MarshalIndent(st.Outputs, "", "  ")
		reportContent = string(data)
	}
	if reportContent != "" {
		rep.Report(reportFormat, summary, reportContent)
	}
	rep.State(st)

	if actionErr != nil {
		rep.Event(repository.EventFailed, "opentofu "+action+" failed: "+actionErr.Error(), nil)
		e.Report("Error: " + actionErr.Error())
		return exitCode(actionErr), errIfNotExit(actionErr)
	}
	rep.Event(repository.EventCompleted, "opentofu "+action+" completed", summaryData(summary))
	return 0, nil
}

func summaryData(s map[string]int) map[string]interface{} {
	if len(s) == 0 {
		return nil
	}
	ans := map[string]interface{}{}
	for k, v := range s {
		ans[k] = v
	}
	return ans
}
