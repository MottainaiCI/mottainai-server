/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"encoding/json"
	"fmt"

	"github.com/mxk/go-flowrate/flowrate"

	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	schema "github.com/MottainaiCI/mottainai-server/pkg/api/schema"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	archive "github.com/MottainaiCI/mottainai-server/pkg/archive"
	"github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	tfspecs "github.com/geaaru/tar-formers/pkg/specs"

	utils "github.com/MottainaiCI/mottainai-server/pkg/utils"
)

func (d *Fetcher) TaskFileList(task string) ([]string, error) {
	var fileList []string

	req := &schema.Request{
		Route:   v1.Schema.GetTaskRoute("artefact_list"),
		Options: map[string]interface{}{":id": task},
		Target:  &fileList,
	}

	err := d.Handle(req)
	if err != nil {
		return []string{}, err
	}

	return fileList, nil
}

func (d *Fetcher) DownloadArtefactsFromTask(taskid, target string, filters []string) error {
	return d.DownloadArtefactsGeneric(taskid, target, "artefact", filters)
}

// UploadFile uploads the artefact path, a file inside the directory art,
// preserving the path relative to art. Symlinks are never followed:
// they are skipped with a warning.
func (fetcher *Fetcher) UploadFile(path, art string) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	switch mode := fi.Mode(); {
	case mode&os.ModeSymlink != 0:
		// The link is uploaded (never its target) when it stays inside
		// the artefacts directory.
		target, err := os.Readlink(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(art, path)
		if err != nil {
			return err
		}
		if err := blobstore.ValidateSymlink("art", "art/"+filepath.ToSlash(rel), target); err != nil {
			fetcher.AppendTaskOutput("[Upload] WARNING: skipping symlink " + path + ": " + err.Error() + "\n")
			return nil
		}
		dir, err := artefactRelativeDir(path, art)
		if err != nil {
			return err
		}
		fetcher.AppendTaskOutput("Uploading symlink " + path + " -> " + target + "\n")
		return fetcher.UploadArtefactSymlink(dir, filepath.Base(path), target)
	case mode.IsDir():
		return nil
	case !mode.IsRegular():
		fetcher.AppendTaskOutput("[Upload] WARNING: skipping " + path + ": not a regular file\n")
		return nil
	}

	rel, err := artefactRelativeDir(path, art)
	if err != nil {
		return err
	}
	fetcher.AppendTaskOutput("Uploading " + path + " to " + rel + "\n")
	return fetcher.UploadArtefactRetry(path, rel, 5)
}

// artefactRelativeDir returns the remote directory of the file path
// inside the directory art (e.g. /art/sub/a.txt -> /sub).
func artefactRelativeDir(path, art string) (string, error) {
	rel, err := filepath.Rel(art, path)
	if err != nil {
		return "", err
	}
	rel = filepath.ToSlash(rel)
	if rel == ".." || strings.HasPrefix(rel, "../") {
		return "", errors.New("the file " + path + " is outside of " + art)
	}
	return CleanRemotePath(filepath.ToSlash(filepath.Dir(filepath.FromSlash(rel)))), nil
}

func (d *Fetcher) DownloadArtefactsFromStorage(storage, target string) error {
	return d.DownloadArtefactsGeneric(storage, target, "storage", []string{})
}

func (d *Fetcher) DownloadArtefactsGeneric(id, target, artefact_type string, filters []string) error {
	var entries []blobstore.Entry
	var err error
	var to_download string
	var filterRegexp []*regexp.Regexp = make([]*regexp.Regexp, 0)

	for _, filter := range filters {
		r, e := regexp.Compile(filter)
		if e != nil {
			d.AppendTaskOutput("Failed compiling regex (" + filter + "):" + e.Error() + "\n")
			return err
		}
		filterRegexp = append(filterRegexp, r)
	}

	// Context of the references: the task of the agent.
	rc := d.Ref
	if d.docID != "" {
		rc = RefContext{Task: d.docID}
	}

	// Tar stream transfer (agent.transfer_mode: tar): a request per tree.
	if tarMode, compression := d.TarTransfer(); tarMode &&
		(artefact_type == "namespace" || artefact_type == "artefact") {
		return d.downloadTreeArchive(artefact_type, id, target, compression, rc, filters, nil)
	}

	switch {
	case artefact_type == "namespace":
		n, err := NamespaceResolve(d, id, rc)
		if err != nil {
			d.AppendTaskOutput("[Download] Failed resolving namespace " + id + ": " + err.Error() + "\n")
			return err
		}
		entries, err = NamespaceEntries(d, n.ID, rc)
		if err != nil {
			d.AppendTaskOutput("[Download] Failed getting namespace artefact list" + "\n")
			return err
		}
		to_download = n.Path
	case artefact_type == "storage" && d.storageKey != nil:
		// Encrypted download: the agent lists the files with the task
		// route and the ticket of the handshake (no storage routes).
		entries, err = d.taskStorageFiles(id)
		if err != nil {
			d.AppendTaskOutput("[Download] Failed getting storage file list: " + err.Error() + "\n")
			return err
		}
		to_download = id
	case artefact_type == "storage":
		s, err := StorageResolve(d, id, rc)
		if err != nil {
			d.AppendTaskOutput("Downloading failed during retrieveing storage data : " + err.Error() + "\n")
			return err
		}
		entries, err = StorageEntries(d, s.ID, rc)
		if err != nil {
			d.AppendTaskOutput("[Download] Failed getting storage file list" + "\n")
			return err
		}
		to_download = s.Path
	case artefact_type == "artefact":
		list, err := d.TaskFileList(id)
		if err != nil {
			d.AppendTaskOutput("[Download] Failed getting task artefacts list" + "\n")
			return err
		}
		for _, f := range list {
			entries = append(entries, blobstore.Entry{Path: f})
		}
		to_download, err = d.TaskArtefactsKey(id)
		if err != nil {
			d.AppendTaskOutput("[Download] Failed getting the task " + id + ": " + err.Error() + "\n")
			return err
		}
	default:
		return errors.New("invalid artefact type " + artefact_type)
	}

	err = os.MkdirAll(target, os.ModePerm)
	if err != nil {
		d.AppendTaskOutput("[Download] Error: " + err.Error() + "\n")
		return err
	}
	d.AppendTaskOutput("[Download] " + artefact_type + " artefacts from " + id + "\n")
	success := true
	for _, entry := range entries {
		file := entry.Path
		trials := 5
		done := true
		skipped := false
		if len(filters) > 0 {
			skipped = true
			// Check if artefacts match with filter
			for _, filter := range filterRegexp {
				if filter.MatchString(file) {
					skipped = false
					break
				}
			}
		}

		if skipped {
			d.AppendTaskOutput("[Download] File " + file + " filtered." + "\n")
			continue
		}

		if entry.Symlink != "" {
			// The link is recreated, its target is never downloaded.
			if err := createSafeSymlink(target, file, entry.Symlink); err != nil {
				d.AppendTaskOutput("[Download] Symlink " + file + " skipped: " + err.Error() + "\n")
			} else {
				d.AppendTaskOutput("[Download] Symlink " + file + " -> " + entry.Symlink + "\n")
			}
			continue
		}

		reldir, _ := filepath.Split(file)
		for done {

			if trials < 0 {
				done = false
				success = false
			}
			err := os.MkdirAll(filepath.Join(target, reldir), os.ModePerm)
			if err != nil {
				d.AppendTaskOutput("[Download] Error: " + err.Error() + "\n")
				return err
			}
			location := d.BaseURL + d.Config.GetWeb().BuildURI("") + "/" + artefact_type + "/" +
				utils.PathEscape(to_download) + utils.PathEscape(file)
			encrypted := artefact_type == "storage" && d.storageKey != nil
			if encrypted {
				// Encrypted download with the session key negotiated on
				// task setup (ticket in header). The files are decrypted
				// on inject phase.
				route := v1.Schema.GetTaskRoute("storage_download").InterpolatePath(
					map[string]interface{}{":id": d.docID, ":sid": id})
				location = d.BaseURL + d.Config.GetWeb().BuildURI("") +
					strings.TrimSuffix(route, "/*") + utils.PathEscape(file)
			}

			d.AppendTaskOutput("[Download]  " + location + " to " + filepath.Join(target, file) + "\n")
			download := d.Download
			if encrypted {
				download = d.downloadStorageEncrypted
			}
			if ok, err := download(location, filepath.Join(target, file)); !ok {
				d.AppendTaskOutput("[Download] failed : " + err.Error() + "\n")
				trials--
			} else {
				done = false
				d.AppendTaskOutput("[Download] succeeded " + "\n")
			}

		}

	}

	if !success {
		return errors.New("Download failed")
	}

	return nil
}

func (d *Fetcher) DownloadArtefactsFromNamespace(namespace, target string, filters []string) error {
	return d.DownloadArtefactsGeneric(namespace, target, "namespace", filters)
}

func responseSuccess(resp *http.Response) bool {
	if resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		return true
	} else {
		return false
	}
}

func (d *Fetcher) DownloadResource(url string, dst io.Writer, rateLimit int64) (bool, error) {
	return d.downloadResource(url, path.Base(url), dst, rateLimit)
}

// downloadResource downloads the url in dst reporting the progress
// with the name in input.
func (d *Fetcher) downloadResource(url, name string, dst io.Writer, rateLimit int64) (bool, error) {
	t, err := d.doRequest(&restRequest{
		Method: http.MethodGet,
		Url:    url,
		Header: http.Header{},
		Retry:  true,
	})
	if err != nil {
		return false, err
	}
	defer t.Rip()

	response := t.Response
	var body io.Reader = response.Body
	if rateLimit != 0 {
		body = flowrate.NewReader(response.Body, 1024*rateLimit)
	}

	if !responseSuccess(response) {
		return false, errors.New("Error: " + response.Status)
	}

	progress := d.startProgress(ProgressDownload, name, response.ContentLength)
	_, err = io.Copy(dst, &progressReader{r: body, p: progress})
	progress.Done(err)
	if err != nil {
		return false, err
	}
	return true, nil
}

func (d *Fetcher) Download(url, where string) (bool, error) {
	fileName := where

	if d.Config.GetAgent().DownloadRateLimit != 0 {
		// KB
		d.AppendTaskOutput("Download with bandwidth limit of: " +
			strconv.FormatInt(1024*d.Config.GetAgent().DownloadRateLimit, 10) + "\n")
	}

	output, err := os.Create(fileName)
	if err != nil {
		return false, err
	}
	defer output.Close()

	return d.downloadResource(url, where, output, d.Config.GetAgent().DownloadRateLimit)
}

// UploadStorageFile uploads a file in the storage (reference resolved
// with the context of the fetcher).
func (f *Fetcher) UploadStorageFile(ref, fullpath, relativepath string) error {
	_, file := filepath.Split(fullpath)

	id, err := storageID(f, ref, f.Ref)
	if err != nil {
		return err
	}
	req := &schema.Request{
		Route: v1.Schema.GetStorageRoute("upload"),
		Options: map[string]interface{}{
			"name": file,
			"path": relativepath,
			":id":  id,
		},
	}

	if err := f.HandleUploadLargeFile(req, "file", fullpath, f.ChunkSize); err != nil {
		if f.docID != "" {
			// Called by an agent: report the error on the task output.
			f.AppendTaskOutput("[Upload] Error while uploading artefact " + file + ": " + err.Error() + "\n")
		}
		return err
	}
	return nil
}

func (f *Fetcher) UploadArtefactRetry(fullpath, relativepath string, trials int) error {
	trial := 1
	err := f.UploadArtefact(fullpath, relativepath)
	for err != nil && trial < trials {
		trial++
		f.AppendTaskOutput("[Upload] Trial " + strconv.Itoa(trial) + "\n")
		err = f.UploadArtefact(fullpath, relativepath)
	}
	return err
}

func (f *Fetcher) UploadArtefact(fullpath, relativepath string) error {
	_, file := filepath.Split(fullpath)

	req := &schema.Request{
		Route: v1.Schema.GetTaskRoute("artefact_upload"),
		Options: map[string]interface{}{
			"name": file,
			"path": relativepath,
			":id":  f.docID,
		},
	}

	if err := f.HandleUploadLargeFile(req, "file", fullpath, f.ChunkSize); err != nil {
		f.AppendTaskOutput("[Upload] Error while uploading artefact " + file + ": " + err.Error() + "\n")
		return err
	}
	return nil
}

// UploadNamespaceFile uploads a file in the namespace (reference
// resolved with the context of the fetcher).
func (f *Fetcher) UploadNamespaceFile(ref, fullpath, relativepath string) error {
	_, file := filepath.Split(fullpath)

	id, err := namespaceID(f, ref, f.Ref)
	if err != nil {
		return err
	}
	req := &schema.Request{
		Route: v1.Schema.GetNamespaceRoute("upload"),
		Options: map[string]interface{}{
			"name": file,
			"path": relativepath,
			":id":  id,
		},
	}
	return f.HandleUploadLargeFile(req, "file", fullpath, f.ChunkSize)
}

// TaskArtefactsKey returns the key of the artefacts of the task
// (<org>/<project>/users/<user>/<task>).
func (f *Fetcher) TaskArtefactsKey(id string) (string, error) {
	data, err := f.GetTask(id)
	if err != nil {
		return "", err
	}
	var t struct {
		ID           string `json:"ID"`
		ArtefactsKey string `json:"artefacts_key"`
	}
	if err := json.Unmarshal(data, &t); err != nil {
		return "", err
	}
	if t.ArtefactsKey != "" {
		return t.ArtefactsKey, nil
	}
	return id, nil
}

// createSafeSymlink creates the symlink file (relative to the directory
// root) with the target only when the target is relative and stays
// inside root: a link never exposes the files outside of the downloaded
// tree. An existing file is replaced.
func createSafeSymlink(root, file, target string) error {
	rel := strings.TrimPrefix(filepath.ToSlash(file), "/")
	if err := blobstore.ValidateSymlink("root", "root/"+rel, target); err != nil {
		return err
	}
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), os.ModePerm); err != nil {
		return err
	}
	if fi, err := os.Lstat(p); err == nil {
		if fi.IsDir() {
			return errors.New("a directory with the same name exists")
		}
		os.Remove(p)
	}
	return os.Symlink(target, p)
}

// uploadLink uploads a symlink with the form of the upload route.
func (f *Fetcher) uploadLink(route schema.Route, id, relativepath, name, target string) error {
	res, err := f.HandleAPIResponse(&schema.Request{
		Route: route,
		Options: map[string]interface{}{
			":id":     id,
			"path":    relativepath,
			"name":    name,
			"symlink": target,
		},
	})
	if err != nil {
		return err
	}
	if res.Status != "ok" {
		if res.Error != "" {
			return errors.New(res.Error)
		}
		return errors.New("upload of the symlink failed")
	}
	return nil
}

// UploadArtefactSymlink uploads a symlink in the artefacts of the task.
func (f *Fetcher) UploadArtefactSymlink(relativepath, name, target string) error {
	return f.uploadLink(v1.Schema.GetTaskRoute("artefact_upload"), f.docID, relativepath, name, target)
}

// UploadNamespaceSymlink uploads a symlink in the namespace.
func (f *Fetcher) UploadNamespaceSymlink(ref, relativepath, name, target string) error {
	id, err := namespaceID(f, ref, f.Ref)
	if err != nil {
		return err
	}
	return f.uploadLink(v1.Schema.GetNamespaceRoute("upload"), id, relativepath, name, target)
}

// UploadStorageSymlink uploads a symlink in the storage.
func (f *Fetcher) UploadStorageSymlink(ref, relativepath, name, target string) error {
	id, err := storageID(f, ref, f.Ref)
	if err != nil {
		return err
	}
	return f.uploadLink(v1.Schema.GetStorageRoute("upload"), id, relativepath, name, target)
}

// DownloadArtefactsWithSpec downloads a namespace (kind "namespace") or
// the artefacts of a task (kind "artefact") as tar stream selected and
// renamed by the specfile (always tar, whatever the transfer mode).
func (d *Fetcher) DownloadArtefactsWithSpec(id, target, kind string, filters []string, spec *tfspecs.SpecFile) error {
	rc := d.Ref
	if d.docID != "" {
		rc = RefContext{Task: d.docID}
	}
	return d.downloadTreeArchive(kind, id, target, d.TransferCompression(), rc, filters, spec)
}

// downloadTreeArchive downloads a namespace or the artefacts of a task
// as tar stream and extracts it in target.
func (d *Fetcher) downloadTreeArchive(kind, id, target, compression string, rc RefContext,
	filters []string, spec *tfspecs.SpecFile) error {
	var route schema.Route
	exportRoute := ""
	opts := map[string]interface{}{}
	if kind == "namespace" {
		n, err := NamespaceResolve(d, id, rc)
		if err != nil {
			d.AppendTaskOutput("[Download] Failed resolving namespace " + id + ": " + err.Error() + "\n")
			return err
		}
		route = v1.Schema.GetNamespaceRoute("archive")
		exportRoute = "namespace"
		opts = rc.options(map[string]interface{}{":id": n.ID})
	} else {
		route = v1.Schema.GetTaskRoute("artefact_archive")
		opts[":id"] = id
	}
	var report *archive.Report
	var err error
	if spec != nil {
		if exportRoute == "namespace" {
			route = v1.Schema.GetNamespaceRoute("archive_export")
		} else {
			route = v1.Schema.GetTaskRoute("artefact_archive_export")
		}
		d.AppendTaskOutput("[Download] " + kind + " " + id + " as tar stream with specfile (" + compression + ")\n")
		report, err = d.ExportArchive(route, opts,
			archive.ExportRequest{Compression: compression, Filters: filters, Spec: spec}, target)
	} else {
		d.AppendTaskOutput("[Download] " + kind + " " + id + " as tar stream (" + compression + ")\n")
		report, err = d.DownloadArchive(route, opts, target, compression, filters)
	}
	if err != nil {
		d.AppendTaskOutput("[Download] failed: " + err.Error() + "\n")
		return err
	}
	for _, s := range report.Skipped {
		d.AppendTaskOutput("[Download] skipped unsafe entry " + s + "\n")
	}
	d.AppendTaskOutput(fmt.Sprintf("[Download] %d files (%d bytes), %d symlinks\n",
		report.Files, report.Bytes, report.Symlinks))
	return nil
}
