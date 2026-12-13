/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package utils

import (
	"errors"
	"fmt"
	"io"
	"os"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	event "github.com/MottainaiCI/mottainai-server/pkg/event"

	cobra "github.com/spf13/cobra"
)

// UploadCommand implements the upload of a file or of a directory
// (recursively) used by the namespace and storage upload commands.
type UploadCommand struct {
	Source   string
	Target   string
	Excludes []string
	DryRun   bool
	Replace  bool
	Output   io.Writer

	// Upload uploads a single file.
	Upload client.UploadFunc
	// UploadLink uploads a symlink (relative and inside the source).
	UploadLink client.UploadLinkFunc
	// Remove removes the target path before the upload (--replace).
	Remove func(target string) error
}

// AddUploadFlags defines the flags of the upload commands.
func AddUploadFlags(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.StringArrayP("exclude", "e", []string{},
		"Regex of the paths to exclude, matched against the path relative to\n"+
			"the source directory, e.g. 'sub/file.txt' (repeatable)")
	flags.Bool("dry-run", false, "Show the files to upload without uploading them")
	flags.Bool("replace", false,
		"Remove the target path on the server before the upload")
}

// NewUploadCommand parses the arguments <id> <file|dir> [<target-path>]
// and the flags of the upload commands.
func NewUploadCommand(cmd *cobra.Command, args []string) (*UploadCommand, error) {
	if len(args) < 2 || args[0] == "" || args[1] == "" {
		return nil, errors.New("You need to define an id and a file or a directory to upload.")
	}
	ans := &UploadCommand{
		Source: args[1],
		Target: "/",
		Output: os.Stdout,
	}
	if len(args) > 2 && args[2] != "" {
		ans.Target = args[2]
	}
	ans.Target = client.CleanRemotePath(ans.Target)
	ans.Excludes, _ = cmd.Flags().GetStringArray("exclude")
	ans.DryRun, _ = cmd.Flags().GetBool("dry-run")
	ans.Replace, _ = cmd.Flags().GetBool("replace")
	return ans, nil
}

// CheckAPIResponse returns an error if the API call failed.
func CheckAPIResponse(res event.APIResponse, err error) error {
	if err != nil {
		return err
	}
	if res.Error != "" {
		return errors.New(res.Error)
	}
	if res.Status == "error" {
		return errors.New("request failed")
	}
	return nil
}

// Run executes the upload and returns the exit code.
func (u *UploadCommand) Run() int {
	opts := client.NewUploadTreeOptions()
	opts.DryRun = u.DryRun
	opts.Output = u.Output
	for _, e := range u.Excludes {
		if err := opts.AddExclude(e); err != nil {
			fmt.Fprintln(u.Output, "ERROR:", err.Error())
			return 1
		}
	}

	tree := client.NewUploadTree(u.Source, u.Target, opts)
	tree.UploadLink = u.UploadLink
	if err := tree.Scan(); err != nil {
		fmt.Fprintln(u.Output, "ERROR:", err.Error())
		return 1
	}

	if u.Replace {
		if u.DryRun {
			fmt.Fprintf(u.Output, "[dry-run] Removing %s\n", u.Target)
		} else {
			fmt.Fprintf(u.Output, "Removing %s\n", u.Target)
			if err := u.Remove(u.Target); err != nil {
				fmt.Fprintf(u.Output, "ERROR: removing %s: %s\n", u.Target, err.Error())
				return 1
			}
		}
	}

	report := tree.Run(u.Upload)
	for _, f := range report.Failed {
		fmt.Fprintf(u.Output, "FAILED: %s: %s\n", f.Source, f.Reason)
	}
	fmt.Fprintln(u.Output, report.Summary())
	if report.HasErrors() {
		return 1
	}
	return 0
}
