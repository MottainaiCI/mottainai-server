/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	archive "github.com/MottainaiCI/mottainai-server/pkg/archive"
	tfspecs "github.com/geaaru/tar-formers/pkg/specs"

	guard "github.com/geaaru/rest-guard/pkg/guard"
	specs "github.com/geaaru/rest-guard/pkg/specs"
	"github.com/mxk/go-flowrate/flowrate"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	event "github.com/MottainaiCI/mottainai-server/pkg/event"
	nodes "github.com/MottainaiCI/mottainai-server/pkg/nodes"
	queues "github.com/MottainaiCI/mottainai-server/pkg/queues"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	storagecrypt "github.com/MottainaiCI/mottainai-server/pkg/storagecrypt"
)

var _ HttpClient = &Fetcher{}

type HttpClient interface {
	AppendTaskOutput(string) (event.APIResponse, error)

	GetTask(string) ([]byte, error)
	AbortTask()
	DownloadArtefactsFromTask(string, string, []string) error
	DownloadArtefactsFromNamespace(string, string, []string) error
	DownloadArtefactsFromStorage(string, string) error
	DownloadResource(string, io.Writer, int64) (bool, error)
	UploadFile(string, string) error
	FailTask(string)
	SetTaskField(string, string) (event.APIResponse, error)
	// The remotes of the ssh executor are sent at the first registration.
	RegisterNode(string, string, bool, map[string]int, []string, int, ...nodes.Remote) (event.APIResponse, error)
	Doc(string)
	SetUploadChunkSize(int)
	SetupTask() (event.APIResponse, error)
	FinishTask()
	ErrorTask()
	SuccessTask()
	StreamOutput(io.Reader)
	RunTask()

	SettingCreate(data map[string]interface{}) (event.APIResponse, error)
	SettingRemove(id string) (event.APIResponse, error)
	SettingUpdate(data map[string]interface{}) (event.APIResponse, error)
	PlanDelete(id string) (event.APIResponse, error)
	PlanCreate(taskdata map[string]interface{}) (event.APIResponse, error)
	SetBaseURL(url string)
	SetActiveReport(b bool)
	// SetProgress sets the progress trackers of uploads and downloads.
	SetProgress(p ProgressFactory)
	// SetLogger sets the receiver of the messages of the transfers
	// when the client isn't used by a task.
	SetLogger(l func(string))
	SetToken(t string)
	SetBasicUsername(u string)
	SetBasicPassword(p string)
	HandleRaw(req *schema.Request, fn func(io.ReadCloser) error) error
	Handle(req *schema.Request) error
	HandleAPIResponse(req *schema.Request) (event.APIResponse, error)
	HandleUploadLargeFile(request *schema.Request, paramName string, filePath string, chunkSize int) error
	TaskLog(id string) ([]byte, error)
	TaskDelete(id string) (event.APIResponse, error)
	SetTaskStatus(status string) (event.APIResponse, error)
	StartTask(id string) (event.APIResponse, error)
	StopTask(id string) (event.APIResponse, error)
	CreateTask(taskdata map[string]interface{}) (event.APIResponse, error)
	CloneTask(id string) (event.APIResponse, error)
	TaskLogArtefact(id string) ([]byte, error)
	TaskStream(id, pos string) ([]byte, error)
	AllTasks() ([]byte, error)
	SetTaskResult(result string) (event.APIResponse, error)
	SetTaskOutput(output string) (event.APIResponse, error)
	WebHookTaskUpdate(id string, data map[string]interface{}) (event.APIResponse, error)
	WebHookPipelineUpdate(id string, data map[string]interface{}) (event.APIResponse, error)
	WebHookDelete(id string) (event.APIResponse, error)
	WebHookDeleteTask(id string) (event.APIResponse, error)
	WebHookDeletePipeline(id string) (event.APIResponse, error)
	WebHookEdit(data map[string]interface{}) (event.APIResponse, error)
	WebHookCreate(t string) (event.APIResponse, error)
	TokenDelete(id string) (event.APIResponse, error)
	TokenCreate() (event.APIResponse, error)
	UploadStorageFile(storageid, fullpath, relativepath string) error
	UploadArtefactRetry(fullpath, relativepath string, trials int) error
	UploadArtefact(fullpath, relativepath string) error
	UploadNamespaceFile(namespace, fullpath, relativepath string) error
	UploadNamespaceSymlink(ref, relativepath, name, target string) error
	UploadStorageSymlink(ref, relativepath, name, target string) error
	UploadArtefactSymlink(relativepath, name, target string) error
	// Tar stream transfer (agent.transfer_mode: tar).
	TarTransfer() (bool, string)
	TransferCompression() string
	UploadArtefactsArchive(dir, compression string, ignore []string, spec *tfspecs.SpecFile) (*archive.Report, error)
	UploadNamespaceArchive(ref, dir, compression string, ignore []string, spec *tfspecs.SpecFile) (*archive.Report, error)
	DownloadArtefactsWithSpec(id, target, kind string, filters []string, spec *tfspecs.SpecFile) error
	UserCreate(data map[string]interface{}) (event.APIResponse, error)
	UserRemove(id string) (event.APIResponse, error)
	UserUpdate(id string, data map[string]interface{}) (event.APIResponse, error)
	UserSet(id, t string) (event.APIResponse, error)
	UserUnset(id, t string) (event.APIResponse, error)
	PipelineDelete(id string) (event.APIResponse, error)
	PipelineCreate(taskdata map[string]interface{}) (event.APIResponse, error)
	GetBaseURL() (url string)
	// SetRefContext sets the context of the relative references of
	// namespaces and storages.
	SetRefContext(RefContext)
	RemoveNode(id string) (event.APIResponse, error)
	// NodeSelfTasks returns the tasks of the node of the calling agent.
	NodeSelfTasks(target interface{}) error
	TaskFileList(task string) ([]string, error)
	DownloadArtefactsGeneric(id, target, artefact_type string, filters []string) error
	Download(url, where string) (bool, error)

	SecretDelete(id string) (event.APIResponse, error)
	SecretEdit(data map[string]interface{}) (event.APIResponse, error)
	SecretCreate(t string) (event.APIResponse, error)

	// NodeQueue methods
	NodeQueueCreate(agentKey, nodeId string, queues map[string][]string) (event.APIResponse, error)
	NodeQueueDelete(agentKey, nodeId string) (event.APIResponse, error)
	NodeQueueDelById(nodeQueueId string) (event.APIResponse, error)
	NodeQueueAddTask(agentKey, nodeId, queue, taskid string) (event.APIResponse, error)
	NodeQueueDelTask(agentKey, nodeId, queue, taskid string) (event.APIResponse, error)
	NodeQueueGetTasks(id string) (queues.NodeQueues, error)

	// Queue methods
	// QueueCreate creates the queue of the organization (id).
	QueueCreate(orgID, name string) (event.APIResponse, error)
	QueueDelete(qid string) (event.APIResponse, error)
	QueueGetQid(name string) (string, error)
	QueueAddTaskInProgress(qid, taskid string) (event.APIResponse, error)
	QueueDelTaskInProgress(qid, taskid string) (event.APIResponse, error)
	QueueDelTaskInWaiting(qid, taskid string) (event.APIResponse, error)

	// Storage encryption
	TaskStorageKey(taskid string) (*storagecrypt.Key, error)
	SetStorageKey(k *storagecrypt.Key)
	GetStorageKey() *storagecrypt.Key

	// Daily task statistics
	StatsDaily(from, to string, target interface{}) error
}

type Fetcher struct {
	ChunkSize int
	BaseURL   string
	docID     string
	// TODO: this could be handled directly from Config
	Token string
	// Agent token and node id used by the agents (see NewAgentClient).
	AgentToken string
	NodeID     string
	// TODO: this could be handled directly from Config
	TrustedCert   string
	Username      string
	Pass          string
	Jar           *http.CookieJar
	ActiveReports bool
	Config        *setting.Config

	// Retries and RetryIntervalMs are used for idempotent requests.
	Retries         int
	RetryIntervalMs int

	// Guard is the rest-guard instance used to execute the requests.
	Guard *guard.RestGuard
	// Service is the rest-guard service of the Mottainai server
	// (built from BaseURL) used for idempotent requests.
	Service        *specs.RestService
	serviceNoRetry *specs.RestService
	guardErr       error

	// Key of the task used to download the storages encrypted.
	storageKey *storagecrypt.Key

	// Context of the relative references of namespaces and storages
	// (organization and project) used by the CLI.
	Ref RefContext

	// Progress trackers of the transfers and logger of the messages
	// when the client isn't used by a task (CLI).
	progress ProgressFactory
	logger   func(string)
}

func NewTokenClient(host, token string, config *setting.Config) HttpClient {
	f := NewBasicClient(config)
	f.SetBaseURL(host)
	f.SetToken(token)
	return f
}

func NewBasicAuthClient(host, user, pass string, config *setting.Config) HttpClient {
	f := NewBasicClient(config)
	f.SetBaseURL(host)
	f.SetBasicUsername(user)
	f.SetBasicPassword(pass)
	return f
}

func NewClient(host string, config *setting.Config) HttpClient {
	f := NewBasicClient(config)
	f.SetBaseURL(host)
	return f
}

func NewFetcher(docID string, config *setting.Config) HttpClient {
	f := NewClient(config.GetWeb().AppURL, config)
	f.Doc(docID)
	return f
}

func NewBasicClient(config *setting.Config) HttpClient {
	// Basic constructor
	f := &Fetcher{
		Config:          config,
		ChunkSize:       512,
		Retries:         DefaultRetries,
		RetryIntervalMs: DefaultRetryIntervalMs,
	}

	if len(config.GetGeneral().TLSCert) > 0 {
		f.TrustedCert = config.GetGeneral().TLSCert
	}

	// NOTE: the error (for example an invalid trusted cert) is
	// returned on the first request.
	f.GetGuard()

	return f
}

func New(docID string, config *setting.Config) HttpClient {
	f := NewClient(config.GetWeb().AppURL, config)
	f.Doc(docID)
	return f
}

func (f *Fetcher) GetBaseURL() (url string) {
	url = f.BaseURL
	return
}
func (f *Fetcher) SetBaseURL(url string) {
	f.BaseURL = url
	f.rebuildServices()
}
func (f *Fetcher) SetRefContext(r RefContext) { f.Ref = r }

func (f *Fetcher) SetActiveReport(b bool) {
	f.ActiveReports = b
}
func (f *Fetcher) SetToken(t string) {
	f.Token = t
}

func (f *Fetcher) SetBasicUsername(u string) {
	f.Username = u
}

func (f *Fetcher) SetBasicPassword(p string) {
	f.Pass = p
}

func (f *Fetcher) Doc(id string) {
	f.docID = id
}

func (f *Fetcher) SetUploadChunkSize(s int) {
	f.ChunkSize = s
}

func (f *Fetcher) setAuthHeader(r *http.Request) *http.Request {
	if len(f.AgentToken) > 0 {
		r.Header.Set("Authorization", nodes.AgentAuthScheme+" "+f.AgentToken)
		if f.NodeID != "" {
			r.Header.Set(nodes.NodeIDHeader, f.NodeID)
		}
	} else if len(f.Token) > 0 {
		r.Header.Add("Authorization", "token "+f.Token)
	} else if len(f.Username) > 0 && len(f.Pass) > 0 {
		r.Header.Add("Authorization", "Basic "+
			base64.StdEncoding.EncodeToString(
				[]byte(f.Username+":"+f.Pass),
			))
	}
	return r
}

func (f *Fetcher) HandleRaw(req *schema.Request, fn func(io.ReadCloser) error) error {
	baseurl := f.BaseURL + f.Config.GetWeb().BuildURI("")
	// The schema helper is used to compute method, url, query
	// and body of the request. The request is then executed
	// through rest-guard.
	request, err := req.NewAPIHTTPRequest(baseurl)
	if err != nil {
		return err
	}

	t, err := f.doRequest(newRestRequestFromHTTP(request))
	if err != nil {
		return err
	}
	defer t.Rip()
	req.Response = t.Response

	return fn(req.Response.Body)
}

func (f *Fetcher) Handle(req *schema.Request) error {
	return f.HandleRaw(req, func(b io.ReadCloser) error {
		buf := new(bytes.Buffer)
		n, err := buf.ReadFrom(b)
		if n == 0 {
			return errors.New("Received empty response from server")
		} else if err != nil {
			return err
		}

		req.ResponseRaw = buf.Bytes()

		return json.Unmarshal(req.ResponseRaw, req.Target)
	})
}

func (f *Fetcher) HandleAPIResponse(req *schema.Request) (event.APIResponse, error) {
	resp := &event.APIResponse{
		Request: req,
	}
	req.Target = resp
	err := f.Handle(req)
	if err != nil {
		return *resp, err
	}

	return *resp, nil
}

func (f *Fetcher) HandleUploadLargeFile(request *schema.Request, paramName string, filePath string, chunkSize int) error {

	option := request.Options
	baseurl := f.BaseURL + f.Config.GetWeb().BuildURI("")

	//open file and retrieve info. Symlinks are never followed.
	file, fi, err := openRegularNoFollow(filePath)
	if err != nil {
		return err
	}
	defer file.Close()

	//buffer for storing multipart data
	byteBuf := &bytes.Buffer{}

	//part: parameters
	mpWriter := multipart.NewWriter(byteBuf)

	for key, value := range option {
		// The interpolations of the path aren't fields of the form.
		if strings.HasPrefix(key, ":") {
			continue
		}
		err = mpWriter.WriteField(key, value.(string))
		if err != nil {
			return err
		}
	}

	//part: file
	mpWriter.CreateFormFile(paramName, fi.Name())
	contentType := mpWriter.FormDataContentType()

	nmulti := byteBuf.Len()
	multi := make([]byte, nmulti)
	_, err = byteBuf.Read(multi)
	if err != nil {
		return err
	}
	//part: latest boundary
	//when multipart closed, latest boundary is added
	mpWriter.Close()
	nboundary := byteBuf.Len()
	lastBoundary := make([]byte, nboundary)
	_, err = byteBuf.Read(lastBoundary)
	if err != nil {
		return err
	}

	//use pipe to pass request
	rd, wr := io.Pipe()
	defer rd.Close()

	name := fi.Name()
	if p, ok := option["path"].(string); ok && p != "" {
		name = strings.TrimSuffix(p, "/") + "/" + name
	}
	progress := f.startProgress(ProgressUpload, name, fi.Size())
	var uploadErr error
	defer func() { progress.Done(uploadErr) }()

	go func() {
		defer wr.Close()

		//write multipart
		_, _ = wr.Write(multi)

		//write file
		if chunkSize <= 0 {
			chunkSize = 32 * 1024
		}
		buf := make([]byte, chunkSize)
		for {
			n, err := file.Read(buf)
			if n > 0 {
				if _, werr := wr.Write(buf[:n]); werr != nil {
					return
				}
				progress.Add(int64(n))
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				// Abort the request: a truncated file must not be
				// stored as a valid upload.
				wr.CloseWithError(err)
				return
			}
		}
		//write boundary
		_, _ = wr.Write(lastBoundary)
	}()
	request.Body = rd

	req, err := request.NewAPIHTTPRequest(baseurl)
	if err != nil {
		return err
	}

	var body io.Reader = rd
	// XXX: Yeah, this is just a fancier way of reading slowly from kernel buffers, i know.
	if f.Config.GetAgent().UploadRateLimit != 0 {
		f.AppendTaskOutput("Upload with bandwidth limit of: " + strconv.FormatInt(1024*f.Config.GetAgent().UploadRateLimit, 10) + "\n")
		body = flowrate.NewReader(io.Reader(rd), 1024*f.Config.GetAgent().UploadRateLimit)
	}

	rr := newRestRequestFromHTTP(req)
	rr.Header.Set("Content-Type", contentType)
	rr.Header.Set("Connection", "keep-alive")
	rr.TransferEncoding = []string{"chunked"}
	rr.ContentLength = -1 //totalSize
	// The body is a stream: no retries (see UploadArtefactRetry) and
	// no client timeout.
	rr.Retry = false
	rr.NoTimeout = true
	used := false
	rr.GetBody = func() (io.ReadCloser, error) {
		if used {
			return nil, errors.New("upload body already consumed")
		}
		used = true
		return io.NopCloser(body), nil
	}

	t, err := f.doRequest(rr)
	if err != nil {
		uploadErr = err
		return err
	}
	defer t.Rip()
	resp := t.Response
	request.Response = resp

	respBody := &bytes.Buffer{}
	_, err = respBody.ReadFrom(resp.Body)
	if err != nil {
		uploadErr = err
		return err
	}

	if resp.StatusCode != 200 {
		uploadErr = errors.New("[Upload] Error while uploading " + filePath + ": " +
			strconv.Itoa(resp.StatusCode) + uploadErrorDetail(respBody.Bytes()))
		return uploadErr
	}

	return nil
}
