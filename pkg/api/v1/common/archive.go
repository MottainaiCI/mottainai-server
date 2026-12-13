/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package common

import (
	"io"
	"net/http"
	"strings"

	archive "github.com/MottainaiCI/mottainai-server/pkg/archive"
	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"

	tfspecs "github.com/geaaru/tar-formers/pkg/specs"
	echo "github.com/labstack/echo/v5"
	"gopkg.in/yaml.v3"
)

// Compression returns the compression of the stream of the request
// (query compression or header X-Mottainai-Compression).
func Compression(c *echo.Context) (string, error) {
	v := c.QueryParam("compression")
	if v == "" {
		v = c.Request().Header.Get(archive.HeaderCompression)
	}
	mode, err := archive.ParseCompression(v)
	if err != nil {
		return "", echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	return mode, nil
}

// SendArchive writes the tree of the area as tar stream with the
// compression requested (?compression=, ?filter=<regex> repeatable).
func SendArchive(c *echo.Context, store blobstore.Backend, area blobstore.Area, root string) error {
	mode, err := Compression(c)
	if err != nil {
		return Error(c, err)
	}
	return writeArchive(c, store, area, root, mode,
		archive.Options{Filters: c.QueryParams()["filter"]})
}

// ExportArchive writes the tree of the area as tar stream selected and
// renamed by the specfile of the body (JSON or YAML ExportRequest).
func ExportArchive(c *echo.Context, store blobstore.Backend, area blobstore.Area, root string) error {
	data, err := io.ReadAll(io.LimitReader(c.Request().Body, archive.MaxSpecSize+1))
	if err != nil {
		return Error(c, err)
	}
	if len(data) > archive.MaxSpecSize {
		return Error(c, echo.NewHTTPError(http.StatusRequestEntityTooLarge, "request too large"))
	}
	req := archive.ExportRequest{}
	if err := yaml.Unmarshal(data, &req); err != nil {
		return Error(c, echo.NewHTTPError(http.StatusBadRequest, "invalid request: "+err.Error()))
	}
	if err := archive.CheckSpec(req.Spec); err != nil {
		return Error(c, echo.NewHTTPError(http.StatusBadRequest, err.Error()))
	}
	mode := req.Compression
	if mode == "" {
		if mode, err = Compression(c); err != nil {
			return Error(c, err)
		}
	} else if mode, err = archive.ParseCompression(mode); err != nil {
		return Error(c, echo.NewHTTPError(http.StatusBadRequest, err.Error()))
	}
	return writeArchive(c, store, area, root, mode,
		archive.Options{Filters: req.Filters, Spec: req.Spec})
}

func writeArchive(c *echo.Context, store blobstore.Backend, area blobstore.Area,
	root, mode string, opts archive.Options) error {
	h := c.Response().Header()
	h.Set("Content-Type", archive.ContentType)
	h.Set(archive.HeaderCompression, mode)
	h.Set("Cache-Control", "no-store")
	c.Response().WriteHeader(http.StatusOK)
	w, err := archive.NewWriter(c.Response(), mode)
	if err != nil {
		return nil
	}
	// On error the stream is truncated: the client detects it.
	if err := archive.WriteFromStore(c.Request().Context(), w, store, area, root, opts); err != nil {
		return nil
	}
	return w.Close()
}

// ReceiveArchive extracts the tar stream of the body under the tree root
// of the area. The body is the tar stream or a multipart/form-data with
// the part "spec" (specfile YAML/JSON, optional and before the archive)
// and the part "archive" (the tar stream).
func ReceiveArchive(c *echo.Context, store blobstore.Backend, area blobstore.Area, root string) (*archive.Report, error) {
	mode, err := Compression(c)
	if err != nil {
		return nil, err
	}
	ct := c.Request().Header.Get(echo.HeaderContentType)
	if !strings.HasPrefix(ct, echo.MIMEMultipartForm) {
		return extract(c, c.Request().Body, store, area, root, mode, nil)
	}

	mr, err := c.Request().MultipartReader()
	if err != nil {
		return nil, echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	var spec *tfspecs.SpecFile
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			return nil, echo.NewHTTPError(http.StatusBadRequest, "missing archive part")
		}
		if err != nil {
			return nil, echo.NewHTTPError(http.StatusBadRequest, err.Error())
		}
		switch part.FormName() {
		case "spec":
			data, err := io.ReadAll(io.LimitReader(part, archive.MaxSpecSize+1))
			if err != nil {
				return nil, err
			}
			if len(data) > archive.MaxSpecSize {
				return nil, echo.NewHTTPError(http.StatusRequestEntityTooLarge, "specfile too large")
			}
			if spec, err = archive.ParseSpec(data); err != nil {
				return nil, echo.NewHTTPError(http.StatusBadRequest, err.Error())
			}
		case "compression":
			data, _ := io.ReadAll(io.LimitReader(part, 64))
			if mode, err = archive.ParseCompression(strings.TrimSpace(string(data))); err != nil {
				return nil, echo.NewHTTPError(http.StatusBadRequest, err.Error())
			}
		case "archive":
			return extract(c, part, store, area, root, mode, spec)
		}
		part.Close()
	}
}

func extract(c *echo.Context, body io.Reader, store blobstore.Backend, area blobstore.Area,
	root, mode string, spec *tfspecs.SpecFile) (*archive.Report, error) {
	r, err := archive.NewReader(body, mode)
	if err != nil {
		return nil, echo.NewHTTPError(http.StatusBadRequest, err.Error())
	}
	defer r.Close()
	return archive.ExtractToStore(c.Request().Context(), r, store, area, root, spec)
}
