/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"context"
	"errors"
	"fmt"

	"encoding/json"

	archive "github.com/MottainaiCI/mottainai-server/pkg/archive"
	binding "github.com/MottainaiCI/mottainai-server/pkg/binding"
	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"

	tfspecs "github.com/geaaru/tar-formers/pkg/specs"

	"gopkg.in/yaml.v3"

	"io/ioutil"
	"os"
	"path"
	"path/filepath"

	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	"github.com/MottainaiCI/mottainai-server/pkg/utils"
	flock "github.com/theckman/go-flock"
)

type Task struct {
	ID string `json:"ID" form:"ID"` // ARMv7l overflows :(

	Name       string   `json:"name" yaml:"name" form:"name"`
	Source     string   `json:"source" yaml:"source,omitempty" form:"source"`
	Script     []string `json:"script" yaml:"script,omitempty" form:"script"`
	Directory  string   `json:"directory" yaml:"directory,omitempty" form:"directory"`
	Type       string   `json:"type" yaml:"type,omitempty" form:"type"`
	Status     string   `json:"status,omitempty" yaml:"status,omitempty" form:"status"`
	Output     string   `json:"output,omitempty" yaml:"output,omitempty" form:"output"`
	Result     string   `json:"result,omitempty" yaml:"result,omitempty" form:"result"`
	Entrypoint []string `json:"entrypoint,omitempty" yaml:"entrypoint,omitempty" form:"entrypoint"`
	Namespace  string   `json:"namespace" yaml:"namespace,omitempty" form:"namespace"`
	Commit     string   `json:"commit,omitempty" yaml:"commit,omitempty" form:"commit"`
	PrivKey    string   `json:"privkey,omitempty" yaml:"privkey,omitempty" form:"privkey"`
	AuthHosts  string   `json:"authhosts" yaml:"authhosts,omitempty" form:"authhosts"`
	Node       string   `json:"node_id" yaml:"node_id,omitempty" form:"node_id"`
	Owner      string   `json:"owner_id" yaml:"owner_id,omitempty" form:"owner_id"`
	// Project of the task. On creation it could be also "<org>/<project>".
	ProjectID string `json:"project_id,omitempty" yaml:"project_id,omitempty" form:"project_id"`
	Image     string `json:"image" yaml:"image,omitempty" form:"image"`
	// Remote is the remote (ssh-compose) of the agent where the task runs
	// with the ssh executor (and the remote of the ssh-compose IaC
	// workflows).
	Remote string `json:"remote,omitempty" yaml:"remote,omitempty" form:"remote"`
	// Branch of the source repository checked out (Commit has priority).
	Branch string `json:"branch,omitempty" yaml:"branch,omitempty" form:"branch"`
	// Repository of the project (pkg/repository) whose workflow created
	// the task, with the workflow, the action (e.g. plan, apply) and the
	// properties of the tool ("key=value").
	RepositoryID string   `json:"repository_id,omitempty" yaml:"repository_id,omitempty" form:"repository_id"`
	Workflow     string   `json:"workflow,omitempty" yaml:"workflow,omitempty" form:"workflow"`
	Action       string   `json:"action,omitempty" yaml:"action,omitempty" form:"action"`
	Properties   []string `json:"properties,omitempty" yaml:"properties,omitempty" form:"properties"`
	ExitStatus   string   `json:"exit_status" yaml:"exit_status,omitempty" form:"exit_status"`
	Storage      string   `json:"storage" yaml:"storage,omitempty" form:"storage"`
	ArtefactPath string   `json:"artefact_path" yaml:"artefact_path,omitempty" form:"artefact_path"`
	// Key of the artefacts of the task in the area of the artefacts
	// (<org>/<project>/users/<user>/<task-id>). Set by the server.
	ArtefactsKey        string   `json:"artefacts_key,omitempty" yaml:"artefacts_key,omitempty" form:"-"`
	ArtefactPushFilters []string `json:"artefact_push_filters" yaml:"artefact_push_filters,omitempty"  form:"artefact_push_filters"`
	StoragePath         string   `json:"storage_path" yaml:"storage_path,omitempty" form:"storage_path"`
	RootTask            string   `json:"root_task" yaml:"root_task,omitempty" form:"root_task"`
	Prune               string   `json:"prune" yaml:"prune,omitempty" form:"prune"`
	CacheImage          string   `json:"cache_image" yaml:"cache_image,omitempty" form:"cache_image"`
	CacheClean          string   `json:"cache_clean" yaml:"cache_clean,omitempty" form:"cache_clean"`
	PublishMode         string   `json:"publish_mode" yaml:"publish_mode,omitempty" form:"publish_mode"`
	PipelineID          string   `json:"pipeline_id" yaml:"pipeline_id,omitempty" form:"pipeline_id"`

	NamespaceMerged  string   `json:"namespace_merged" yaml:"namespace_merged,omitempty" form:"namespace_merged"`
	NamespaceFilters []string `json:"namespace_filters" yaml:"namespace_filters,omitempty" form:"namespace_filters"`
	TagNamespace     string   `json:"tag_namespace" yaml:"tag_namespace,omitempty" form:"tag_namespace"`

	CreatedTime string `json:"created_time" yaml:"created_time,omitempty" form:"created_time"`
	StartTime   string `json:"start_time" yaml:"start_time,omitempty" form:"start_time"`
	EndTime     string `json:"end_time" yaml:"end_time,omitempty" form:"end_time"`
	UpdatedTime string `json:"last_update_time" yaml:"last_update_time,omitempty" form:"last_update_time"`
	Queue       string `json:"queue" yaml:"queue,omitempty" form:"queue"`
	Retry       string `json:"retry" yaml:"retry,omitempty" form:"retry"`

	Delayed     string   `json:"eta" yaml:"eta,omitempty" form:"eta"`
	TimeOut     float64  `json:"timeout" yaml:"timeout,omitempty" form:"timeout"`
	Binds       []string `json:"binds" yaml:"binds,omitempty" form:"binds"`
	Environment []string `json:"environment" yaml:"environment,omitempty" form:"environment"`
	// Secrets delivered to the agent with the session key negotiated at
	// task bootstrap and injected as env variables or files. On form
	// requests the value is gob encoded (see routes/schema).
	Secrets SecretRefs `json:"secrets,omitempty" yaml:"secrets,omitempty" form:"secrets"`
	// Temporary using string until move form away from API
	DisablePushOnFailure string `json:"disable_push_on_failure" yaml:"disable_push_on_failure,omitempty" form:"disable_push_on_failure"`

	Quota string `json:"quota" yaml:"quota,omitempty" form:"quota"`

	// Specfiles of tar-stream (tar-formers): with a specfile the files of
	// the task are transferred as tar streams (whatever the transfer
	// mode of the agent) and the server filters and renames the entries
	// (match_prefix, ignore_files, ignore_regexes, rename, rename_paths,
	// writer.dirs/files for the input).
	//
	// TarStreamInputSpec: input of the task, the download of the
	// namespaces and of the artefacts of the root tasks (alternative to
	// namespace_filters).
	TarStreamInputSpec *tfspecs.SpecFile `json:"tarstream_input_spec,omitempty" yaml:"tarstream_input_spec,omitempty" form:"tarstream_input_spec"`
	// TarStreamOutputSpec: output of the task, the artefacts written by
	// the upload (alternative to artefact_push_filters).
	TarStreamOutputSpec *tfspecs.SpecFile `json:"tarstream_output_spec,omitempty" yaml:"tarstream_output_spec,omitempty" form:"tarstream_output_spec"`
}

// specKeys are the fields with a specfile: in the maps (forms and
// database documents) they are stored as JSON text.
var specKeys = []string{"tarstream_input_spec", "tarstream_output_spec"}

func init() {
	// The forms of the tasks have the specfiles as YAML/JSON text.
	binding.RegisterFormDecoder(reflect.TypeOf(tfspecs.SpecFile{}), func(text string, target interface{}) error {
		s, err := archive.ParseSpec([]byte(text))
		if err != nil {
			return err
		}
		if s != nil {
			*target.(*tfspecs.SpecFile) = *s
		}
		return nil
	})
}

// CheckTarStreamSpecs checks the specfiles of the task: a specfile is an
// alternative to the regex filters of the same direction.
func (t *Task) CheckTarStreamSpecs() error {
	if t.TarStreamInputSpec != nil {
		if len(t.NamespaceFilters) > 0 {
			return errors.New("tarstream_input_spec and namespace_filters are alternatives")
		}
		if err := archive.CheckSpec(t.TarStreamInputSpec); err != nil {
			return fmt.Errorf("tarstream_input_spec: %w", err)
		}
	}
	if t.TarStreamOutputSpec != nil {
		if len(t.ArtefactPushFilters) > 0 {
			return errors.New("tarstream_output_spec and artefact_push_filters are alternatives")
		}
		if err := archive.CheckSpec(t.TarStreamOutputSpec); err != nil {
			return fmt.Errorf("tarstream_output_spec: %w", err)
		}
	}
	return nil
}

// specFromValue returns the specfile of a map value (JSON/YAML text or
// object).
func specFromValue(v interface{}) *tfspecs.SpecFile {
	switch val := v.(type) {
	case nil:
		return nil
	case *tfspecs.SpecFile:
		return val
	case string:
		s, _ := archive.ParseSpec([]byte(val))
		return s
	default:
		data, err := json.Marshal(val)
		if err != nil {
			return nil
		}
		s, _ := archive.ParseSpec(data)
		return s
	}
}

type Plan struct {
	*Task   `yaml:",inline" json:",inline"`
	Planned string `json:"planned" yaml:"planned,omitempty" form:"planned"`
}

func NewPlanFromMap(t map[string]interface{}) Plan {
	tk := NewTaskFromMap(t)
	var planned string
	if str, ok := t["planned"].(string); ok {
		planned = str
	}
	pl := Plan{Task: &tk}
	pl.Planned = planned
	return pl
}

func (t *Plan) ToMap() map[string]interface{} {

	ts := make(map[string]interface{})
	val := reflect.ValueOf(t).Elem()
	for i := 0; i < val.NumField(); i++ {
		valueField := val.Field(i)
		typeField := val.Type().Field(i)
		tag := typeField.Tag

		ts[tag.Get("form")] = valueField.Interface()
	}
	val = reflect.ValueOf(t.Task).Elem()
	for i := 0; i < val.NumField(); i++ {
		valueField := val.Field(i)
		typeField := val.Type().Field(i)
		tag := typeField.Tag

		ts[tag.Get("form")] = valueField.Interface()
	}
	specsToText(ts)
	return ts
}
func (t *Task) ToMap() map[string]interface{} {

	ts := make(map[string]interface{})
	val := reflect.ValueOf(t).Elem()
	for i := 0; i < val.NumField(); i++ {
		valueField := val.Field(i)
		typeField := val.Type().Field(i)
		tag := typeField.Tag

		ts[tag.Get("form")] = valueField.Interface()
	}
	specsToText(ts)
	return ts
}

// specsToText converts the specfiles and the secrets of the map in JSON
// text (the values of the forms are strings).
func specsToText(ts map[string]interface{}) {
	for _, k := range specKeys {
		if sp, ok := ts[k].(*tfspecs.SpecFile); ok {
			ts[k] = archive.SpecString(sp)
		}
	}
	if refs, ok := ts["secrets"].(SecretRefs); ok {
		ts["secrets"] = refs.String()
	}
}

func (t *Task) Trials() int {

	ret, err := strconv.Atoi(t.Retry)
	if err != nil {
		return 0
	}

	return ret
}

func NewPlanFromJson(data []byte) Plan {
	var t Plan
	json.Unmarshal(data, &t)
	return t
}

func NewTaskFromJson(data []byte) Task {
	var t Task
	json.Unmarshal(data, &t)
	return t
}

func FetchTask(fetcher client.HttpClient, tid string) (Task, error) {
	task_data, err := fetcher.GetTask(tid)

	if err != nil {
		return Task{}, err
	}
	return NewTaskFromJson(task_data), nil
}

func NewTaskFromMap(t map[string]interface{}) Task {

	var (
		source               string
		script               []string
		directory            string
		namespace            string
		commit               string
		tasktype             string
		output               string
		image                string
		status               string
		result               string
		exit_status          string
		created_time         string
		start_time           string
		end_time             string
		last_update_time     string
		storage              string
		storage_path         string
		artefact_path        string
		quota                string
		root_task            string
		prune                string
		namespace_merged     string
		tag_namespace        string
		name                 string
		cache_image          string
		cache_clean          string
		queue                string
		owner, node          string
		privkey              string
		environment          []string
		binds                []string
		namespace_filters    []string
		artefact_pfilters    []string
		disablePushOnFailure string
	)

	binds = make([]string, 0)
	environment = make([]string, 0)
	script = make([]string, 0)
	namespace_filters = make([]string, 0)
	artefact_pfilters = make([]string, 0)
	// Default mode maintains compatibility with first
	// implementation where merged namespace was the
	// logic
	namespace_merged = "true"

	if arr, ok := t["binds"].([]interface{}); ok {
		for _, v := range arr {
			binds = append(binds, v.(string))
		}
	}

	if arr, ok := t["environment"].([]interface{}); ok {
		for _, v := range arr {
			environment = append(environment, v.(string))
		}
	}

	if arr, ok := t["script"].([]interface{}); ok {
		for _, v := range arr {
			script = append(script, v.(string))
		}
	}
	if arr, ok := t["namespace_filters"].([]interface{}); ok {
		for _, v := range arr {
			namespace_filters = append(namespace_filters, v.(string))
		}
	}
	if arr, ok := t["artefact_push_filters"].([]interface{}); ok {
		for _, v := range arr {
			artefact_pfilters = append(artefact_pfilters, v.(string))
		}
	}

	if i, ok := t["name"].(string); ok {
		name = i
	}
	if i, ok := t["owner_id"].(string); ok {
		owner = i
	}
	if i, ok := t["node_id"].(string); ok {
		node = i
	}
	if str, ok := t["queue"].(string); ok {
		queue = str
	}
	if str, ok := t["root_task"].(string); ok {
		root_task = str
	}
	if str, ok := t["exit_status"].(string); ok {
		exit_status = str
	}
	if str, ok := t["source"].(string); ok {
		source = str
	}
	if str, ok := t["privkey"].(string); ok {
		privkey = str
	}
	if str, ok := t["directory"].(string); ok {
		directory = str
	}
	if str, ok := t["type"].(string); ok {
		tasktype = str
	}
	if str, ok := t["quota"].(string); ok {
		quota = str
	}
	if str, ok := t["task"].(string); ok {
		tasktype = str
	}
	if str, ok := t["namespace"].(string); ok {
		namespace = str
	}
	if str, ok := t["commit"].(string); ok {
		commit = str
	}
	if str, ok := t["output"].(string); ok {
		output = str
	}
	if str, ok := t["result"].(string); ok {
		result = str
	}
	if str, ok := t["cache_clean"].(string); ok {
		cache_clean = str
	}
	if str, ok := t["tag_namespace"].(string); ok {
		tag_namespace = str
	}
	artefacts_key, _ := t["artefacts_key"].(string)
	if str, ok := t["namespace_merged"].(string); ok {
		namespace_merged = str
	}
	if str, ok := t["status"].(string); ok {
		status = str
	}
	if str, ok := t["image"].(string); ok {
		image = str
	}
	if str, ok := t["storage"].(string); ok {
		storage = str
	}
	if str, ok := t["created_time"].(string); ok {
		created_time = str
	}
	if str, ok := t["start_time"].(string); ok {
		start_time = str
	}
	if str, ok := t["last_update_time"].(string); ok {
		last_update_time = str
	}
	if str, ok := t["end_time"].(string); ok {
		end_time = str
	}
	if str, ok := t["storage_path"].(string); ok {
		storage_path = str
	}
	if str, ok := t["artefact_path"].(string); ok {
		artefact_path = str
	}
	if str, ok := t["prune"].(string); ok {
		prune = str
	}
	if str, ok := t["cache_image"].(string); ok {
		cache_image = str
	}

	var timeout float64
	if str, ok := t["timeout"].(float64); ok {
		timeout = str
	}
	var delayed string
	if str, ok := t["string"].(string); ok {
		delayed = str
	}
	var publish string
	if str, ok := t["publish_mode"].(string); ok {
		publish = str
	}
	var entrypoint []string
	entrypoint = make([]string, 0)

	if arr, ok := t["entrypoint"].([]interface{}); ok {
		for _, v := range arr {
			entrypoint = append(entrypoint, v.(string))
		}
	}

	var id string
	if str, ok := t["ID"].(string); ok {
		id = str
	}
	var pipelineId string
	if str, ok := t["pipeline_id"].(string); ok {
		pipelineId = str
	}

	var retry string
	if str, ok := t["retry"].(string); ok {
		retry = str
	}

	if f, ok := t["dsable_push_on_failure"].(string); ok {
		disablePushOnFailure = f
	}

	project_id, _ := t["project_id"].(string)
	secrets := secretRefsFromValue(t["secrets"])
	remote, _ := t["remote"].(string)
	branch, _ := t["branch"].(string)
	repositoryID, _ := t["repository_id"].(string)
	workflow, _ := t["workflow"].(string)
	action, _ := t["action"].(string)
	var properties []string
	switch arr := t["properties"].(type) {
	case []interface{}:
		for _, v := range arr {
			if str, ok := v.(string); ok {
				properties = append(properties, str)
			}
		}
	case []string:
		properties = arr
	}

	task := Task{
		Retry:                retry,
		ID:                   id,
		PipelineID:           pipelineId,
		Queue:                queue,
		Source:               source,
		PrivKey:              privkey,
		Script:               script,
		Quota:                quota,
		Delayed:              delayed,
		Directory:            directory,
		Type:                 tasktype,
		Namespace:            namespace,
		NamespaceFilters:     namespace_filters,
		Commit:               commit,
		Name:                 name,
		Entrypoint:           entrypoint,
		Output:               output,
		PublishMode:          publish,
		Result:               result,
		Status:               status,
		Storage:              storage,
		StoragePath:          storage_path,
		ArtefactPath:         artefact_path,
		ArtefactPushFilters:  artefact_pfilters,
		Image:                image,
		Remote:               remote,
		Branch:               branch,
		RepositoryID:         repositoryID,
		Workflow:             workflow,
		Action:               action,
		Properties:           properties,
		ExitStatus:           exit_status,
		CreatedTime:          created_time,
		StartTime:            start_time,
		EndTime:              end_time,
		UpdatedTime:          last_update_time,
		RootTask:             root_task,
		NamespaceMerged:      namespace_merged,
		TagNamespace:         tag_namespace,
		ArtefactsKey:         artefacts_key,
		Node:                 node,
		Prune:                prune,
		CacheImage:           cache_image,
		Environment:          environment,
		Binds:                binds,
		CacheClean:           cache_clean,
		Owner:                owner,
		ProjectID:            project_id,
		Secrets:              secrets,
		TimeOut:              timeout,
		DisablePushOnFailure: disablePushOnFailure,
		TarStreamInputSpec:   specFromValue(t["tarstream_input_spec"]),
		TarStreamOutputSpec:  specFromValue(t["tarstream_output_spec"]),
	}
	return task
}

// Property returns the value of a property ("key=value") of the task.
func (t *Task) Property(key string) string {
	for _, p := range t.Properties {
		if k, v, ok := strings.Cut(p, "="); ok && k == key {
			return v
		}
	}
	return ""
}

func FromFile(file string) (*Task, error) {
	var t *Task
	content, err := ioutil.ReadFile(file)
	if err != nil {
		return t, err
	}
	if err := json.Unmarshal(content, &t); err != nil {
		return t, err
	}
	return t, nil
}
func PlanFromYaml(file string) (*Plan, error) {
	var t *Plan
	content, err := ioutil.ReadFile(file)
	if err != nil {
		return t, err
	}
	if err := yaml.Unmarshal(content, &t); err != nil {
		return t, err
	}
	return t, nil
}
func PlanFromJSON(file string) (*Plan, error) {
	var t *Plan
	content, err := ioutil.ReadFile(file)
	if err != nil {
		return t, err
	}
	if err := json.Unmarshal(content, &t); err != nil {
		return t, err
	}
	return t, nil
}
func PipelineFromJSON(file string) (*Pipeline, error) {
	var t *Pipeline
	content, err := ioutil.ReadFile(file)
	if err != nil {
		return t, err
	}
	if err := json.Unmarshal(content, &t); err != nil {
		return t, err
	}
	return t, nil
}

func FromYamlFile(file string) (*Task, error) {
	var t *Task
	content, err := ioutil.ReadFile(file)
	if err != nil {
		return t, err
	}
	if err := yaml.Unmarshal(content, &t); err != nil {
		return t, err
	}
	return t, nil
}

func (t *Task) Reset() {
	t.Output = ""
	t.Result = setting.TASK_RESULT_UNKNOWN
	t.Status = ""
	t.ExitStatus = ""
	t.CreatedTime = time.Now().UTC().Format("20060102150405")
	t.EndTime = ""
	t.UpdatedTime = time.Now().UTC().Format("20060102150405")
	t.Owner = ""
	t.Node = ""
	t.StartTime = ""
}

func (t *Task) IsOwner(id string) bool {

	if id == t.Owner {
		return true
	}

	return false
}
func (t *Task) Working() bool {

	if t.IsSetup() || t.IsRunning() {
		return true
	}
	return false
}
func (t *Task) IsSetup() bool {

	if t.Status == setting.TASK_STATE_SETUP {
		return true
	}
	return false
}

func (t *Task) IsRunning() bool {

	if t.Status == setting.TASK_STATE_RUNNING {
		return true
	}
	return false
}
func (t *Task) IsWaiting() bool {

	if t.Status == setting.TASK_STATE_WAIT {
		return true
	}
	return false
}

func (t *Task) ClearBuildLog(artefactPath string) {
	os.RemoveAll(path.Join(artefactPath, t.ArtefactsDir(), "build_"+t.ID+".log"))
}

func (t *Task) Clear(artefactPath string, lockPath string) {
	os.RemoveAll(path.Join(artefactPath, t.ArtefactsDir()))
	os.RemoveAll(path.Join(lockPath, t.ID+".lock"))
}

func (t *Task) GetLogPart(pos int, artefactPath string, lockPath string) string {
	var b3 []byte
	err := t.LockSection(func() error {
		// The log is never read through a symlink.
		file, err := blobstore.OpenFileNoFollow(path.Join(artefactPath, t.ArtefactsDir(), "build_"+t.ID+".log"), os.O_RDONLY, 0)
		if err != nil {
			return err
		}
		_, err = file.Seek(int64(pos), 0)
		if err != nil {
			return err
		}
		fi, err := file.Stat()
		if err != nil {
			return err
		}

		b3 = make([]byte, fi.Size()-int64(pos))
		_, err = file.Read(b3)
		if err != nil {
			return err
		}

		return nil
	}, lockPath)

	if err != nil {
		return ""
	}
	return string(b3)
}

func (t *Task) TailLog(pos int, artefactPath string, lockPath string) string {
	var b3 []byte
	err := t.LockSection(func() error {
		// The log is never read through a symlink.
		file, err := blobstore.OpenFileNoFollow(path.Join(artefactPath, t.ArtefactsDir(), "build_"+t.ID+".log"), os.O_RDONLY, 0)
		if err != nil {
			return err
		}

		fi, err := file.Stat()
		if err != nil {
			return err
		}

		where := fi.Size() - int64(pos)
		if int64(pos) > fi.Size() {
			where = 0
		}

		_, err = file.Seek(where, 0)
		if err != nil {
			return err
		}

		b3 = make([]byte, int64(pos))
		_, err = file.Read(b3)
		if err != nil {
			return err
		}

		return nil
	}, lockPath)

	if err != nil {
		return ""
	}
	return string(b3)
}

func (t *Task) LockSection(f func() error, lockPath string) error {
	os.MkdirAll(lockPath, os.ModePerm)
	lockfile := path.Join(lockPath, t.ID+".lock")
	fileLock := flock.NewFlock(lockfile)

	locked, err := fileLock.TryLock()
	if err != nil {
		return err
	}

	if locked {
		err := f()
		fileLock.Unlock()
		return err
	}
	return nil
}

func (t *Task) AppendBuildLog(s string, artefactPath string, lockPath string) error {

	os.MkdirAll(path.Join(artefactPath, t.ArtefactsDir()), os.ModePerm)
	return t.LockSection(func() error {

		file, err := blobstore.OpenFileNoFollow(path.Join(artefactPath, t.ArtefactsDir(), "build_"+t.ID+".log"), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0644)
		if err != nil {
			return err
		}

		defer file.Close()

		if _, err = file.WriteString(s); err != nil {
			return err
		}
		return nil
	}, lockPath)

}

func (t *Task) IsStopped() bool {
	if t.Status == setting.TASK_STATE_STOPPED || t.Status == setting.TASK_STATE_ASK_STOP {
		return true
	}

	return false
}
func (t *Task) IsDone() bool {
	if t.Status == setting.TASK_STATE_DONE {
		return true
	}

	return false
}

func (t *Task) WantsClean() bool {
	if len(t.CacheClean) > 0 {
		return true
	}

	return false
}

func (t *Task) IsSuccess() bool {
	if t.ExitStatus == "0" {
		return true
	}

	return false
}

func (t *Task) IsDisablePushOnFailure() bool {
	if t.DisablePushOnFailure == "" || t.DisablePushOnFailure == "true" || t.DisablePushOnFailure == "yes" {
		return true
	}
	return false
}

func (t *Task) PushOnFailure() bool { return !t.IsDisablePushOnFailure() }

func (t *Task) IsNamespaceMerged() bool {
	if t.NamespaceMerged == "" || t.NamespaceMerged == "true" || t.NamespaceMerged == "yes" {
		return true
	}
	return false
}

func (t *Task) IsPublishAppendMode() bool {
	if t.PublishMode == setting.TASK_PUBLISH_MODE_APPEND {
		return true
	}

	return false
}

// HandleStatus executes the callbacks of the end of the task: on
// success onSuccess publishes the artefacts (tag_namespace).
func (t *Task) HandleStatus(onSuccess func(*Task) error) error {
	if t.Status != setting.TASK_STATE_DONE {
		return nil
	}
	if t.ExitStatus == "0" && onSuccess != nil {
		return onSuccess(t)
	}
	return nil
}

// ArtefactsDir returns the key of the artefacts of the task (the id for
// the tasks created without organization).
func (t *Task) ArtefactsDir() string {
	if t.ArtefactsKey != "" {
		return t.ArtefactsKey
	}
	return t.ID
}

func (t *Task) DecodeStatus(state string) string {
	if state == "0" {
		return setting.TASK_RESULT_SUCCESS
	}

	return setting.TASK_RESULT_FAILED
}

func (t *Task) Artefacts(artefactPath string) []string {
	return utils.TreeList(filepath.Join(artefactPath, t.ArtefactsDir()))
}

// ArtefactsFrom returns the artefacts of the task stored on the backend
// merged with the local files (the build log is always local).
func (t *Task) ArtefactsFrom(store blobstore.Backend, artefactPath string) []string {
	local := t.Artefacts(artefactPath)
	if store == nil || store.Type() == blobstore.BackendDir {
		return local
	}
	remote, err := store.List(context.Background(), blobstore.AreaArtefacts, t.ArtefactsDir())
	if err != nil {
		return local
	}
	seen := map[string]bool{}
	ans := []string{}
	for _, l := range [][]string{local, remote} {
		for _, f := range l {
			if !seen[f] {
				seen[f] = true
				ans = append(ans, f)
			}
		}
	}
	return ans
}
