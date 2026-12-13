/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package ui

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

func TestTable(t *testing.T) {
	tbl := NewTable("ID", "Status").Append("1", "success").Append("2", "failed").SetFooter("Total", "2")
	s := ansi.Strip(tbl.String())
	for _, want := range []string{"ID", "Status", "success", "failed", "Total", "╭", "╯"} {
		if !strings.Contains(s, want) {
			t.Errorf("table without %q:\n%s", want, s)
		}
	}
	if tbl.Len() != 2 {
		t.Errorf("unexpected len %d", tbl.Len())
	}
}

func TestTransfersPlain(t *testing.T) {
	var out bytes.Buffer
	tr := &Transfers{title: "download", plain: true, out: &out, start: time.Now()}
	tr.Filter = func(l string) bool { return strings.HasPrefix(l, "skip") }
	p := tr.Track("download", "dir/file.bin", 2048)
	p.Add(1024)
	p.Add(1024)
	p.Done(nil)
	p.Done(nil) // ignored
	tr.Track("upload", "bad.bin", -1).Done(errors.New("boom"))
	tr.Log("hello\nskip me\n")
	tr.Close()
	s := ansi.Strip(out.String())
	for _, want := range []string{"✓ ↓ dir/file.bin 2.0 KiB", "✗ ↑ bad.bin boom", "hello", "1 transferred, 2.0 KiB", "1 failed"} {
		if !strings.Contains(s, want) {
			t.Errorf("output without %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "skip me") {
		t.Errorf("filtered line printed:\n%s", s)
	}
}

func TestFormat(t *testing.T) {
	if Bytes(512) != "512 B" || Bytes(1536) != "1.5 KiB" || Bytes(-1) != "?" {
		t.Errorf("bytes: %s %s", Bytes(512), Bytes(1536))
	}
	if Age(time.Now().Add(-3*time.Hour).UTC().Format(time.RFC3339)) != "3h" {
		t.Errorf("age: %s", Age(time.Now().Add(-3*time.Hour).UTC().Format(time.RFC3339)))
	}
	if Age("x") != "x" || Age("") != "" {
		t.Error("age of invalid values")
	}
}
