/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package static

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	context "github.com/MottainaiCI/mottainai-server/pkg/context"
	logrus "github.com/sirupsen/logrus"

	echo "github.com/labstack/echo/v5"
)

// Options of the static handlers.
type Options struct {
	// Prefix of the URL (e.g. "artefact"): the handler is registered on
	// <app path>/<prefix>/*.
	Prefix string
	// IndexFile served for the directories (index.html by default).
	IndexFile string
	// ETag adds the ETag header.
	ETag bool
	// NoSymlinks disables the symlinks: a path with a symlink in any
	// component (under the root directory) is not served.
	NoSymlinks  bool
	SkipLogging bool
	// FileSystem (by default the directory).
	FileSystem http.FileSystem
}

// staticFileSystem implements http.FileSystem interface.
type staticFileSystem struct {
	dir        http.Dir
	noSymlinks bool
}

func newStaticFileSystem(directory string, noSymlinks bool) staticFileSystem {
	if !filepath.IsAbs(directory) {
		if wd, err := os.Getwd(); err == nil {
			directory = filepath.Join(wd, directory)
		}
	}
	return staticFileSystem{dir: http.Dir(directory), noSymlinks: noSymlinks}
}

func (sfs staticFileSystem) Open(name string) (http.File, error) {
	if !sfs.noSymlinks {
		return sfs.dir.Open(name)
	}
	return openNoSymlinks(string(sfs.dir), name)
}

// openNoSymlinks opens the file name under root checking with lstat
// that no component is a symlink. The final file is opened with
// O_NOFOLLOW.
func openNoSymlinks(root, name string) (http.File, error) {
	p, fi, err := blobstore.LstatNoFollow(root, name)
	if err != nil {
		return nil, err
	}
	if fi == nil {
		return nil, os.ErrNotExist
	}
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		return nil, blobstore.ErrSymlink
	case fi.IsDir():
		return os.Open(p)
	case fi.Mode().IsRegular():
		f, _, err := blobstore.OpenNoFollow(p)
		if err != nil {
			return nil, err
		}
		return f, nil
	}
	return nil, os.ErrNotExist
}

func isSymlinkError(err error) bool {
	return errors.Is(err, blobstore.ErrSymlink) || errors.Is(err, blobstore.ErrNotDir)
}

func prepareOptions(dir string, opt Options) Options {
	if opt.IndexFile == "" {
		opt.IndexFile = "index.html"
	}
	if opt.Prefix != "" {
		if opt.Prefix[0] != '/' {
			opt.Prefix = "/" + opt.Prefix
		}
		opt.Prefix = strings.TrimRight(opt.Prefix, "/")
	}
	if opt.FileSystem == nil {
		opt.FileSystem = newStaticFileSystem(dir, opt.NoSymlinks)
	}
	return opt
}

// requestFile returns the path of the file requested (relative to the
// prefix). ok is false if the path isn't under the prefix.
func requestFile(c *context.Context, prefix string) (string, bool) {
	file, err := c.Config().GetWeb().NormalizePath(c.Request().URL.Path)
	if err != nil {
		return "", false
	}
	if prefix != "" {
		if !strings.HasPrefix(file, prefix) {
			return "", false
		}
		file = file[len(prefix):]
	}
	if file == "" {
		file = "/"
	}
	if file[0] != '/' {
		return "", false
	}
	return file, true
}

// Static returns the handler that serves the files of the directory
// without authentication.
func Static(directory string, opt Options) echo.HandlerFunc {
	return authStatic(func(*context.Context) bool { return true }, directory, opt)
}

// AuthStatic serves the files of artefacts, namespaces and storages
// (dir backend) when fn authorizes the request. Symlinks are never
// served to avoid exposing the files of other namespaces/storages.
func AuthStatic(fn func(*context.Context) bool, directory string, opt Options) echo.HandlerFunc {
	opt.NoSymlinks = true
	return authStatic(fn, directory, opt)
}

func authStatic(fn func(*context.Context) bool, directory string, opt Options) echo.HandlerFunc {
	opt = prepareOptions(directory, opt)
	return context.V(func(ctx *context.Context) {
		file, ok := requestFile(ctx, opt.Prefix)
		if !ok {
			ctx.NotFound()
			return
		}
		if !fn(ctx) {
			ctx.NotFound()
			return
		}
		serveFile(ctx, opt, file)
	})
}

// GenerateETag generates an ETag from the size, the name and the
// modification time of the file.
func GenerateETag(fileSize, fileName, modTime string) string {
	h := sha1.Sum([]byte(fileSize + fileName + modTime))
	return "\"" + hex.EncodeToString(h[:]) + "\""
}

func serveFile(ctx *context.Context, opt Options, file string) {
	f, err := opt.FileSystem.Open(file)
	if err != nil {
		ctx.NotFound()
		return
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		ctx.NotFound()
		return
	}

	// Try to serve index file
	if fi.IsDir() {
		// Redirect if missing trailing slash.
		if !strings.HasSuffix(ctx.Request().URL.Path, "/") {
			http.Redirect(ctx.Response(), ctx.Request(), ctx.Request().URL.Path+"/", http.StatusFound)
			return
		}

		file = path.Join(file, opt.IndexFile)
		f, err = opt.FileSystem.Open(file)
		if err != nil {
			ctx.NotFound()
			return
		}
		defer f.Close()

		fi, err = f.Stat()
		if err != nil || fi.IsDir() {
			ctx.NotFound()
			return
		}
	}

	if !opt.SkipLogging {
		ctx.Log().WithFields(logrus.Fields{
			"component": "web",
			"path":      file,
		}).Info("Serving static")
	}
	if opt.ETag {
		// The modtime with nanoseconds permits to detect a file replaced
		// within the same second.
		tag := GenerateETag(strconv.FormatInt(fi.Size(), 10), fi.Name(),
			fi.ModTime().UTC().Format(time.RFC3339Nano))
		ctx.Response().Header().Set("ETag", tag)
	}

	http.ServeContent(ctx.Response(), ctx.Request(), file, fi.ModTime(), f)
}
