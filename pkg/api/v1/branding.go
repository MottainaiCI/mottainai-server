/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package apiv1

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	context "github.com/MottainaiCI/mottainai-server/pkg/context"
)

func writeImage(w http.ResponseWriter, req *http.Request, img, url string) error {

	info, err := os.Stat(img)
	if err != nil || info == nil || info.IsDir() {
		return err
	}

	file, err := os.ReadFile(img)
	if err != nil {
		return err
	}

	reader := bytes.NewReader(file)
	ext := filepath.Ext(strings.TrimSpace(img))

	if ext == ".png" {
		w.Header().Set("Content-Type", "image/png")
	} else if ext == ".jpeg" {
		w.Header().Set("Content-Type", "image/jpeg")
	} else if ext == ".ico" {
		w.Header().Set("Content-Type", "image/x-icon")
	} else {
		return errors.New("File format specified for " + img + " is not supported")
	}
	http.ServeContent(w, req, url, info.ModTime(), reader)
	return nil
}

// brandingImage serves the image configured or redirects to the
// default one.
func brandingImage(custom func() string, url, fallback string) context.HandlerFunc {
	return func(ctx *context.Context) error {
		if img := custom(); img != "" {
			return writeImage(ctx.Response(), ctx.Request(), img, url)
		}
		ctx.SubURLRedirect(fallback)
		return nil
	}
}

// InitBranding registers the branding images used by the web UI.
func InitBranding(h *api.Handler) {
	web := h.Config().GetWeb()
	h.App.GET("/favicon", context.H(brandingImage(
		func() string { return web.AppBrandingFavicon }, "/images/favicon", "/favicon.ico")))
	h.App.GET("/images/logo", context.H(brandingImage(
		func() string { return web.AppBrandingLogo }, "/images/logo", "/images/mottainai_logo.png")))
	h.App.GET("/images/logo_small", context.H(brandingImage(
		func() string { return web.AppBrandingLogoSmall }, "/images/logo_small",
		"/images/mottainai_logo_small.png")))
}
