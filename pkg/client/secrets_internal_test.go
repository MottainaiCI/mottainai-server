/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package client

import (
	"testing"

	storagecrypt "github.com/MottainaiCI/mottainai-server/pkg/storagecrypt"
)

func TestOutputMasker(t *testing.T) {
	f := &Fetcher{}
	other := &Fetcher{}
	SetOutputMasker(f, storagecrypt.NewMasker([]byte("s3cr3t")))
	if got := f.maskOutput("v=s3cr3t"); got != "v=***" {
		t.Fatalf("unexpected %q", got)
	}
	if got := other.maskOutput("v=s3cr3t"); got != "v=s3cr3t" {
		t.Fatal("masker of another fetcher applied")
	}
	SetOutputMasker(f, nil)
	if got := f.maskOutput("v=s3cr3t"); got != "v=s3cr3t" {
		t.Fatal("masker not removed")
	}
}
