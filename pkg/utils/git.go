/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package utils

import (
	"errors"
	"os"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
)

// TODO: Git* Can go in a separate object
func GitClone(url, dir string) (*git.Repository, error) {
	//os.RemoveAll(dir)
	r, err := git.PlainClone(dir, false, &git.CloneOptions{
		URL: url,
		//Progress: os.Stdout,
	})
	if err != nil {
		os.RemoveAll(dir)
		return nil, errors.New("Failed cloning repo: " + url + " " + dir + " " + err.Error())
	}
	return r, nil
}

func GitCheckoutCommit(r *git.Repository, commit string) error {
	w, err := r.Worktree()
	if err != nil {
		return err
	}

	err = w.Checkout(&git.CheckoutOptions{
		Hash: plumbing.NewHash(commit),
	})
	if err != nil {
		return err
	}
	return nil
}

func GitCheckoutPullRequest(repo *git.Repository, remote, pullrequest string) error {
	if remote == "" {
		remote = "origin"
	}

	if err := GitFetch(repo, remote, []string{"refs/pull/" + pullrequest + "/head:CI_test"}); err != nil {
		return err
	}
	if err := GitCheckoutCommit(repo, "CI_test"); err != nil {
		return err
	}
	return nil
}

func GitCheckoutMergeRequest(repo *git.Repository, remote, mergeRequest string) error {

	if remote == "" {
		remote = "origin"
	}

	fetchOpts := []string{
		"refs/merge-requests/" + mergeRequest + "/head:CI_test",
	}

	if err := GitFetch(repo, remote, fetchOpts); err != nil {
		return err
	}

	if err := GitCheckoutCommit(repo, "CI_test"); err != nil {
		return err
	}
	return nil
}

func GitFetch(r *git.Repository, remote string, args []string) error {
	var refs []config.RefSpec
	for _, ref := range args {
		refs = append(refs, config.RefSpec(ref))
	}
	err := r.Fetch(&git.FetchOptions{
		RemoteName: remote,
		RefSpecs:   refs,
	})
	if err != nil {
		return err
	}
	return nil
}
