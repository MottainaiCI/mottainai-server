/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package static

import (
	"errors"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	context "github.com/MottainaiCI/mottainai-server/pkg/context"

	logrus "github.com/sirupsen/logrus"
)

// ObjectOptions are the options to serve an object of the backend.
type ObjectOptions struct {
	// Cache-Control header (empty to omit it).
	CacheControl string
	// Redirect to a presigned URL of the backend when the backend
	// enables it (presigned_ttl_sec of the S3 backend).
	AllowPresign bool
	// PublicURL returns the URL of the object readable without token
	// (public dedicated buckets of the namespaces): the client is
	// redirected there.
	PublicURL func(key string) string
	// IndexFile served for the directories (index.html when empty).
	IndexFile string
	// Fallback backend used when the object doesn't exist (the local
	// build logs of the tasks).
	Fallback blobstore.Backend
	// SymlinkURL returns the URL of the target of a symlink (empty when
	// the target isn't inside the resource): the client is redirected,
	// the content of the target is never read here. Without it the
	// symlinks aren't served.
	SymlinkURL func(key, target string) string
}

// ObjectETag returns the ETag of an object: the sha256 of the metadata
// or the ETag of the backend (S3), otherwise an hash of size, name and
// modification time (dir backend).
func ObjectETag(info *blobstore.ObjectInfo) string {
	switch {
	case info.SHA256 != "":
		return `"` + info.SHA256 + `"`
	case info.ETag != "":
		return `"` + info.ETag + `"`
	}
	return GenerateETag(strconv.FormatInt(info.Size, 10), path.Base(info.Key),
		info.ModTime.UTC().Format(time.RFC3339Nano))
}

func statObject(ctx *context.Context, store blobstore.Backend, area blobstore.Area, key string) (*blobstore.ObjectInfo, error) {
	if key == "" {
		return nil, blobstore.ErrNotFound
	}
	return store.Stat(ctx.Request().Context(), area, key)
}

// ServeObject serves an object of an area of the backend with the
// conditional requests (ETag, If-None-Match, If-Modified-Since) and the
// ranges. A request to a directory serves its index file.
func ServeObject(ctx *context.Context, store blobstore.Backend, area blobstore.Area, key string, opt ObjectOptions) {
	req := ctx.Request()
	if opt.IndexFile == "" {
		opt.IndexFile = "index.html"
	}
	key, err := blobstore.CleanKey(key)
	if err != nil {
		ctx.NotFound()
		return
	}

	info, err := statObject(ctx, store, area, key)
	if errors.Is(err, blobstore.ErrNotFound) {
		// Directory: index file
		if idx, ierr := statObject(ctx, store, area, path.Join(key, opt.IndexFile)); ierr == nil {
			if !strings.HasSuffix(req.URL.Path, "/") {
				http.Redirect(ctx.Response(), req, req.URL.Path+"/", http.StatusFound)
				return
			}
			info, key, err = idx, path.Join(key, opt.IndexFile), nil
		} else if opt.Fallback != nil {
			if finfo, ferr := statObject(ctx, opt.Fallback, area, key); ferr == nil {
				store, info, err = opt.Fallback, finfo, nil
			}
		}
	}
	if err != nil {
		if errors.Is(err, blobstore.ErrNotFound) {
			ctx.NotFound()
		} else {
			ctx.ServerError("Error on retrieve file", err)
		}
		return
	}

	if info.Symlink != "" {
		// Never follow the link: redirect to its target (the
		// permissions of the target are checked again).
		if opt.SymlinkURL != nil {
			if u := opt.SymlinkURL(key, info.Symlink); u != "" {
				ctx.Response().Header().Set("X-Mottainai-Symlink", info.Symlink)
				http.Redirect(ctx.Response(), req, u, http.StatusFound)
				return
			}
		}
		ctx.NotFound()
		return
	}

	if opt.PublicURL != nil {
		if url := opt.PublicURL(key); url != "" {
			http.Redirect(ctx.Response(), req, url, http.StatusTemporaryRedirect)
			return
		}
	}
	if opt.AllowPresign {
		// The backend of the object decides (presigned_ttl_sec 0: the
		// download is proxied by the server).
		url, err := store.PresignGet(req.Context(), area, key, 0)
		if err == nil && url != "" {
			http.Redirect(ctx.Response(), req, url, http.StatusTemporaryRedirect)
			return
		}
	}

	h := ctx.Response().Header()
	h.Set("ETag", ObjectETag(info))
	if opt.CacheControl != "" {
		h.Set("Cache-Control", opt.CacheControl)
	}
	if info.ContentType != "" {
		h.Set("Content-Type", info.ContentType)
	}

	r, _, err := store.Get(req.Context(), area, key)
	if err != nil {
		ctx.ServerError("Error on retrieve file", err)
		return
	}
	defer r.Close()

	ctx.Log().WithFields(logrus.Fields{
		"component": "web",
		"area":      string(area),
		"path":      key,
		"backend":   store.Type(),
	}).Debug("Serving object")

	if rs, ok := r.(io.ReadSeeker); ok {
		http.ServeContent(ctx.Response(), req, path.Base(key), info.ModTime, rs)
		return
	}
	// Not seekable reader: no ranges.
	h.Set("Last-Modified", info.ModTime.UTC().Format(http.TimeFormat))
	h.Set("Content-Length", strconv.FormatInt(info.Size, 10))
	if inm := req.Header.Get("If-None-Match"); inm != "" && inm == h.Get("ETag") {
		ctx.Response().WriteHeader(http.StatusNotModified)
		return
	}
	ctx.Response().WriteHeader(http.StatusOK)
	if req.Method != http.MethodHead {
		io.Copy(ctx.Response(), r)
	}
}
