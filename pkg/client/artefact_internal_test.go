/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"path/filepath"
	"testing"
)

func TestArtefactRelativeDir(t *testing.T) {
	art := filepath.FromSlash("/tmp/art")
	for p, expected := range map[string]string{
		"/tmp/art/a.txt":           "/",
		"/tmp/art/sub/a.txt":       "/sub",
		"/tmp/art/a.txt.d/a.txt":   "/a.txt.d",
		"/tmp/art/lib/libfoo/lib":  "/lib/libfoo",
		"/tmp/art/x/tmp/art/y.txt": "/x/tmp/art",
	} {
		got, err := artefactRelativeDir(filepath.FromSlash(p), art)
		if err != nil || got != expected {
			t.Errorf("%s: expected %s, got %s (%v)", p, expected, got, err)
		}
	}
	if _, err := artefactRelativeDir(filepath.FromSlash("/tmp/other/a.txt"), art); err == nil {
		t.Error("expected error for a file outside the artefacts dir")
	}
}
