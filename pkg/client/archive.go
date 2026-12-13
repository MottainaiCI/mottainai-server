/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	archive "github.com/MottainaiCI/mottainai-server/pkg/archive"
	tfspecs "github.com/geaaru/tar-formers/pkg/specs"
)

// Transfer modes of artefacts and namespaces.
const (
	TransferFiles = "files"
	TransferTar   = "tar"
)

// TarTransfer returns true when the agent transfers the trees as tar
// streams (agent.transfer_mode: tar) and the compression to use.
func (f *Fetcher) TarTransfer() (bool, string) {
	if f.Config == nil {
		return false, ""
	}
	a := f.Config.GetAgent()
	if strings.ToLower(a.TransferMode) != TransferTar {
		return false, ""
	}
	mode, err := archive.ParseCompression(a.TransferCompression)
	if err != nil {
		mode = archive.None
	}
	return true, mode
}

// TransferCompression returns the compression of the tar streams
// (agent.transfer_compression, default zstd) also when the transfer
// mode is files: the tasks with a specfile always use the tar streams.
func (f *Fetcher) TransferCompression() string {
	if f.Config != nil {
		if mode, err := archive.ParseCompression(f.Config.GetAgent().TransferCompression); err == nil &&
			f.Config.GetAgent().TransferCompression != "" {
			return mode
		}
	}
	return archive.Zstd
}

// ExportArchive requests with POST the tar stream of the route selected
// and renamed by the specfile of req and extracts it in target.
func (f *Fetcher) ExportArchive(route schema.Route, opts map[string]interface{},
	req archive.ExportRequest, target string) (*archive.Report, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	return f.extractResponse(&schema.Request{Route: route, Options: opts,
		Body: bytes.NewReader(body)}, target, req.Compression)
}

// DownloadArchive downloads the tar stream of the route and extracts it
// in the directory target (the entries that escape target are skipped).
func (f *Fetcher) DownloadArchive(route schema.Route, opts map[string]interface{},
	target, compression string, filters []string) (*archive.Report, error) {
	o := map[string]interface{}{"compression": compression}
	for k, v := range opts {
		o[k] = v
	}
	if len(filters) > 0 {
		o["filter"] = filters
	}
	return f.extractResponse(&schema.Request{Route: route, Options: o}, target, compression)
}

// extractResponse executes the request and extracts the tar stream of
// the response in target.
func (f *Fetcher) extractResponse(req *schema.Request, target, compression string) (*archive.Report, error) {
	var report *archive.Report
	err := f.HandleRaw(req, func(body io.ReadCloser) error {
		if req.Response != nil && req.Response.StatusCode != http.StatusOK {
			data, _ := io.ReadAll(body)
			return fmt.Errorf("download failed: %s%s", req.Response.Status, uploadErrorDetail(data))
		}
		mode := compression
		if req.Response != nil {
			if h := req.Response.Header.Get(archive.HeaderCompression); h != "" {
				mode = h
			}
		}
		var total int64 = -1
		if req.Response != nil {
			total = req.Response.ContentLength
		}
		progress := f.startProgress(ProgressDownload, target+" (tar)", total)
		r, err := archive.NewReader(&progressReader{r: body, p: progress}, mode)
		if err != nil {
			progress.Done(err)
			return err
		}
		defer r.Close()
		report, err = archive.ExtractToDir(r, target)
		progress.Done(err)
		return err
	})
	return report, err
}

// UploadArchive sends the directory dir as tar stream (compressed) to
// the route. The symlinks are sent as links (never their target). With
// a specfile the body is multipart: the part "spec" and then the part
// "archive" with the stream; the server applies filters and renames.
func (f *Fetcher) UploadArchive(route schema.Route, opts map[string]interface{},
	dir, compression string, ignore []string, spec *tfspecs.SpecFile) (*archive.Report, error) {
	pr, pw := io.Pipe()
	contentType := archive.ContentType
	var mw *multipart.Writer
	if spec != nil {
		mw = multipart.NewWriter(pw)
		contentType = mw.FormDataContentType()
	}
	go func() {
		var out io.Writer = pw
		var err error
		if mw != nil {
			err = mw.WriteField("spec", archive.SpecString(spec))
			if err == nil {
				out, err = mw.CreateFormFile("archive", "archive.tar")
			}
		}
		if err == nil {
			var cw io.WriteCloser
			if cw, err = archive.NewWriter(out, compression); err == nil {
				err = archive.WriteDir(cw, dir, ignore)
				if cerr := cw.Close(); err == nil {
					err = cerr
				}
			}
		}
		if mw != nil && err == nil {
			err = mw.Close()
		}
		pw.CloseWithError(err)
	}()
	defer pr.Close()

	o := map[string]interface{}{"compression": compression}
	for k, v := range opts {
		o[k] = v
	}
	req := &schema.Request{Route: route, Options: o, Body: pr}
	baseurl := f.BaseURL + f.Config.GetWeb().BuildURI("")
	httpReq, err := req.NewAPIHTTPRequest(baseurl)
	if err != nil {
		return nil, err
	}
	rr := newRestRequestFromHTTP(httpReq)
	rr.Header.Set("Content-Type", contentType)
	rr.Header.Set(archive.HeaderCompression, compression)
	rr.TransferEncoding = []string{"chunked"}
	rr.ContentLength = -1
	// The body is a stream: no retries and no client timeout.
	rr.Retry = false
	rr.NoTimeout = true
	progress := f.startProgress(ProgressUpload, dir+" (tar)", -1)
	var uploadErr error
	defer func() { progress.Done(uploadErr) }()
	used := false
	rr.GetBody = func() (io.ReadCloser, error) {
		if used {
			return nil, errors.New("upload body already consumed")
		}
		used = true
		return &progressReadCloser{progressReader{r: pr, p: progress}, pr}, nil
	}

	t, err := f.doRequest(rr)
	if err != nil {
		uploadErr = err
		return nil, err
	}
	defer t.Rip()
	data, err := io.ReadAll(t.Response.Body)
	if err != nil {
		uploadErr = err
		return nil, err
	}
	if t.Response.StatusCode != http.StatusOK {
		uploadErr = fmt.Errorf("upload failed: %s%s", t.Response.Status, uploadErrorDetail(data))
		return nil, uploadErr
	}
	report := &archive.Report{}
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(report); err != nil {
		return nil, err
	}
	return report, nil
}

// UploadArtefactsArchive sends the artefacts directory of the task as
// tar stream.
func (f *Fetcher) UploadArtefactsArchive(dir, compression string, ignore []string, spec *tfspecs.SpecFile) (*archive.Report, error) {
	return f.UploadArchive(v1.Schema.GetTaskRoute("artefact_archive_upload"),
		map[string]interface{}{":id": f.docID}, dir, compression, ignore, spec)
}

// UploadNamespaceArchive sends the directory as tar stream into the
// namespace.
func (f *Fetcher) UploadNamespaceArchive(ref, dir, compression string, ignore []string, spec *tfspecs.SpecFile) (*archive.Report, error) {
	return f.UploadNamespaceArchiveTo(ref, dir, "/", compression, ignore, spec)
}

// UploadNamespaceArchiveTo sends the directory as tar stream into the
// directory target of the namespace.
func (f *Fetcher) UploadNamespaceArchiveTo(ref, dir, target, compression string, ignore []string, spec *tfspecs.SpecFile) (*archive.Report, error) {
	id, err := namespaceID(f, ref, f.Ref)
	if err != nil {
		return nil, err
	}
	return f.UploadArchive(v1.Schema.GetNamespaceRoute("archive_upload"),
		f.Ref.options(map[string]interface{}{":id": id, "path": target}), dir, compression, ignore, spec)
}

// DownloadNamespaceArchive downloads the namespace as tar stream (with
// a specfile the server filters and renames the entries).
func (f *Fetcher) DownloadNamespaceArchive(ref, target, compression string, filters []string,
	spec *tfspecs.SpecFile) (*archive.Report, error) {
	id, err := namespaceID(f, ref, f.Ref)
	if err != nil {
		return nil, err
	}
	if spec != nil {
		return f.ExportArchive(v1.Schema.GetNamespaceRoute("archive_export"),
			f.Ref.options(map[string]interface{}{":id": id}),
			archive.ExportRequest{Compression: compression, Filters: filters, Spec: spec}, target)
	}
	return f.DownloadArchive(v1.Schema.GetNamespaceRoute("archive"),
		f.Ref.options(map[string]interface{}{":id": id}), target, compression, filters)
}
