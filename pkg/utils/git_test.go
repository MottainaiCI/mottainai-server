/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package utils

import (
	"io/ioutil"
	"os"
	"testing"
)

var testurl = "https://github.com/MottainaiCI/mottainai-server"

func TestGitClone(t *testing.T) {
	tempdir, err := ioutil.TempDir("", "test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempdir)

	repo, err := GitClone(testurl, tempdir)
	if err != nil {
		t.Fatal(err)
	}
	if repo == nil {
		t.Fatal("Repo should not be nil")
	}
	if _, err := os.Stat(tempdir + "/Makefile"); os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestGitCheckout(t *testing.T) {
	tempdir, err := ioutil.TempDir("", "test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempdir)

	repo, err := GitClone(testurl, tempdir)
	if err != nil {
		t.Fatal(err)
	}
	if repo == nil {
		t.Fatal("Repo should not be nil")
	}

	if _, err := os.Stat(tempdir + "/public/assets/js/lib/data-table/buttons.bootstrap.min.js"); !os.IsNotExist(err) {
		t.Fatal("Deleted file exists")
	}

	err = GitCheckoutCommit(repo, "9bed5fa4c05dc14e8e3f26539f847287c6d9248a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tempdir + "/public/assets/js/lib/data-table/buttons.bootstrap.min.js"); os.IsNotExist(err) {
		t.Fatal("File should exist now")
	}
}

func TestGitFetch(t *testing.T) {
	tempdir, err := ioutil.TempDir("", "test2")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempdir)
	//os.RemoveAll(tempdir)

	repo, err := GitClone(testurl, tempdir)
	if err != nil {
		t.Fatal(err)
	}
	if repo == nil {
		t.Fatal("Repo should not be nil")
	}
	if _, err := os.Stat(tempdir + "/.gitignore"); os.IsNotExist(err) {
		t.Fatal("File should exist now")
	}

	err = GitCheckoutCommit(repo, "a3f87d060e6f8bf9c924c8c586d74a35f70448ce")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tempdir + "/.gitignore"); !os.IsNotExist(err) {
		t.Fatal("File should not exist now")
	}

	err = GitCheckoutPullRequest(repo, "origin", "4")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tempdir + "/.gitignore"); os.IsNotExist(err) {
		t.Fatal("File should exist now")
	}
}
