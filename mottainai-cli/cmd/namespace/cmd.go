/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package namespace

import (
	"fmt"
	"os"
	"strings"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	archive "github.com/MottainaiCI/mottainai-server/pkg/archive"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	namespace "github.com/MottainaiCI/mottainai-server/pkg/namespace"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	tfspecs "github.com/geaaru/tar-formers/pkg/specs"
	cobra "github.com/spf13/cobra"
)

const refHelp = `
A namespace is identified by its id or by a reference:

  <org>/<project>/<name>            namespace of the project
  <org>/<project>/~<user>/<name>    namespace of an user
  <name>                            namespace of the project (--org/--project)
  ~/<name>                          your namespace in the project (--org/--project)
  ~<user>/<name>                    namespace of an user in the project
`

func NewNamespaceCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "namespace [command] [OPTIONS]",
		Short: "Manage namespaces",
		Long:  "Manage namespaces." + refHelp,
	}
	utils.AddRefFlags(cmd)

	cmd.AddCommand(
		newListCommand(config),
		newShowCommand(config),
		newCreateCommand(config),
		newUpdateCommand(config),
		newDeleteCommand(config),
		newFilesCommand(config),
		newUploadCommand(config),
		newRemoveCommand(config),
		newDownloadCommand(config),
		newPublishCommand(config, "tag"),
		newPublishCommand(config, "append"),
		newSyncCommand(config),
		newCloneCommand(config),
		newMigrateCommand(config),
		newBackendsCommand(config),
		newAliasCommand(config),
		newQuotaCommand(config),
	)
	return cmd
}

func newQuotaCommand(config *setting.Config) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "quota [command]",
		Short: "Quota of a namespace (set by the managers of the organization)",
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "show <namespace>",
			Short: "Show the quota with the usage",
			Args:  cobra.ExactArgs(1),
			Run: func(cmd *cobra.Command, args []string) {
				c, rc := utils.CreateRefClient(cmd, config)
				u, err := client.NamespaceQuota(c, args[0], rc)
				utils.Check(err)
				utils.PrintJSON(u)
			},
		},
		&cobra.Command{
			Use:   "set <namespace> <limit>",
			Short: "Set the quota (e.g. 10G; 0 keeps only the accounting)",
			Args:  cobra.ExactArgs(2),
			Run: func(cmd *cobra.Command, args []string) {
				c, rc := utils.CreateRefClient(cmd, config)
				u, err := client.NamespaceQuotaSet(c, args[0], rc, args[1])
				utils.Check(err)
				utils.PrintJSON(u)
			},
		},
		&cobra.Command{
			Use:   "delete <namespace>",
			Short: "Remove the quota",
			Args:  cobra.ExactArgs(1),
			Run: func(cmd *cobra.Command, args []string) {
				c, rc := utils.CreateRefClient(cmd, config)
				utils.Check(client.NamespaceQuotaDelete(c, args[0], rc))
				fmt.Println("Quota removed.")
			},
		},
	)
	return cmd
}

func newListCommand(config *setting.Config) *cobra.Command {
	var f client.NamespaceFilter
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "list [OPTIONS]",
		Short: "List the namespaces visible to the user",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			f.Org, f.Project = rc.Org, rc.Project
			list, err := client.NamespaceList(c, f)
			utils.Check(err)
			if jsonOut {
				utils.PrintJSON(list)
				return
			}
			table := ui.NewTable("Reference", "Id", "Visibility", "Permission", "Aliases")
			for _, n := range list {
				table.Append(n.Ref, n.ID, n.Visibility, n.Permission, strings.Join(n.Aliases, ","))
			}
			table.Render()
		},
	}
	cmd.Flags().StringVar(&f.Scope, "scope", "", "Filter by scope (project, user)")
	cmd.Flags().StringVar(&f.Owner, "owner", "", "Filter by owner of the user namespaces")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "JSON output")
	return cmd
}

func newShowCommand(config *setting.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "show <namespace>",
		Short: "Show a namespace",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			n, err := client.NamespaceShow(c, args[0], rc)
			utils.Check(err)
			utils.PrintJSON(n)
		},
	}
}

// parseTTL parses the TTL flag: "" (unchanged), "default", seconds.
func cacheFlags(cmd *cobra.Command) (*namespace.CacheOptions, bool, error) {
	if !cmd.Flags().Changed("ttl") && !cmd.Flags().Changed("cache-rule") &&
		!cmd.Flags().Changed("immutable") && !cmd.Flags().Changed("cache-private") {
		return nil, false, nil
	}
	c := &namespace.CacheOptions{}
	if cmd.Flags().Changed("ttl") {
		ttl, _ := cmd.Flags().GetInt("ttl")
		c.TTL = &ttl
	}
	c.Immutable, _ = cmd.Flags().GetBool("immutable")
	c.Private, _ = cmd.Flags().GetBool("cache-private")
	rules, _ := cmd.Flags().GetStringArray("cache-rule")
	for _, r := range rules {
		i := strings.LastIndex(r, "=")
		if i <= 0 {
			return nil, false, fmt.Errorf("invalid cache rule %q, expected <regex>=<ttl>", r)
		}
		var ttl int
		if _, err := fmt.Sscanf(r[i+1:], "%d", &ttl); err != nil {
			return nil, false, fmt.Errorf("invalid ttl of the cache rule %q", r)
		}
		c.Rules = append(c.Rules, namespace.CacheRule{Pattern: r[:i], TTL: ttl})
	}
	return c, true, nil
}

func addCacheFlags(cmd *cobra.Command) {
	cmd.Flags().Int("ttl", -1, "TTL (seconds) of the Cache-Control of the files (-1 default of the server, 0 no-cache)")
	cmd.Flags().StringArray("cache-rule", []string{}, "TTL of the files matching a regex: <regex>=<ttl> (repeatable)")
	cmd.Flags().Bool("immutable", false, "The files are immutable (Cache-Control immutable)")
	cmd.Flags().Bool("cache-private", false, "Only the browsers could cache the files (not the CDN)")
}

func newCreateCommand(config *setting.Config) *cobra.Command {
	var spec client.NamespaceSpec
	cmd := &cobra.Command{
		Use:   "create <name> [OPTIONS]",
		Short: "Create a namespace",
		Long: `Create a namespace in the project (--org and --project).

Every user associated to the project creates its namespaces (scope user,
path <org>/<project>/users/<user>/<name>). The managers of the
organization and the administrators of the project create the project
namespaces (--scope project, path <org>/<project>/ns/<name>) and the
namespaces of the other users (--owner).`,
		Args: cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			spec.Organization, spec.Project, spec.Name = rc.Org, rc.Project, args[0]
			cache, ok, err := cacheFlags(cmd)
			utils.Check(err)
			if ok {
				spec.Cache = cache
			}
			n, err := client.NamespaceCreate(c, spec)
			utils.Check(err)
			fmt.Printf("Namespace %s created (%s).\n", n.Ref, n.ID)
		},
	}
	cmd.Flags().StringVar(&spec.Scope, "scope", "user", "Scope: user or project")
	cmd.Flags().StringVar(&spec.Owner, "owner", "", "User of the namespace (managers only)")
	cmd.Flags().StringVar(&spec.Visibility, "visibility", "private", "private or public")
	cmd.Flags().StringVar(&spec.Description, "description", "", "Description")
	cmd.Flags().StringVar(&spec.Backend, "backend", "", "Backend of the files (see `namespace backends`, default: the default backend)")
	cmd.Flags().BoolVar(&spec.ReadOnly, "read-only", false, "Create the namespace read-only")
	cmd.Flags().StringVar(&spec.S3BucketMode, "s3-bucket-mode", "", "Dedicated bucket on a S3 backend: managed (created by Mottainai) or external")
	cmd.Flags().StringVar(&spec.S3Bucket, "s3-bucket", "", "Bucket (managed: default from the template of the backend; external: name of the external bucket)")
	cmd.Flags().BoolVar(&spec.S3PublicDirect, "s3-public-direct", false, "Redirect the downloads to the dedicated bucket readable without token (public namespaces)")
	addCacheFlags(cmd)
	return cmd
}

func newUpdateCommand(config *setting.Config) *cobra.Command {
	var visibility, description string
	cmd := &cobra.Command{
		Use:   "update <namespace> [OPTIONS]",
		Short: "Update visibility, description and cache options of a namespace",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			u := client.NamespaceUpdate{}
			if cmd.Flags().Changed("visibility") {
				u.Visibility = &visibility
			}
			if cmd.Flags().Changed("description") {
				u.Description = &description
			}
			cache, ok, err := cacheFlags(cmd)
			utils.Check(err)
			if ok {
				u.Cache = cache
			}
			if cmd.Flags().Changed("read-only") {
				ro, _ := cmd.Flags().GetBool("read-only")
				u.ReadOnly = &ro
			}
			if cmd.Flags().Changed("s3-public-direct") {
				pd, _ := cmd.Flags().GetBool("s3-public-direct")
				u.S3PublicDirect = &pd
			}
			n, err := client.NamespaceUpdateOptions(c, args[0], rc, u)
			utils.Check(err)
			utils.PrintJSON(n)
		},
	}
	cmd.Flags().StringVar(&visibility, "visibility", "", "private or public")
	cmd.Flags().StringVar(&description, "description", "", "Description")
	cmd.Flags().Bool("read-only", false, "Refuse (--read-only) or allow (--read-only=false) the changes of the files")
	cmd.Flags().Bool("s3-public-direct", false, "Enable (--s3-public-direct) or disable (=false) the redirect to the public dedicated bucket")
	addCacheFlags(cmd)
	return cmd
}

func newBackendsCommand(config *setting.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "backends",
		Short: "List the backends of the namespaces of the platform (superadmins; see org namespace-backends)",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			c, _ := utils.CreateRefClient(cmd, config)
			l, err := client.NamespaceBackends(c)
			utils.Check(err)
			utils.PrintJSON(l)
		},
	}
}

func newMigrateCommand(config *setting.Config) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "migrate <namespace> <backend>",
		Short: "Move the files of a namespace to another backend",
		Long: `Move the files of a namespace to another backend (managers of the
organization). The namespace is read-only during the migration, that runs
in background: follow it with ` + "`namespace show`" + ` (field migration).
At the end the namespace uses the new backend and it's writable again.
With --delete-source the files are removed from the previous backend.

A failed migration leaves the namespace read-only with the error: start
it again or cancel it with --cancel (--force also a running migration
interrupted by a restart of the server).

  $ mottainai-cli namespace --org acme --project ci migrate scratch local
  $ mottainai-cli namespace --org acme --project ci migrate scratch default --delete-source
  $ mottainai-cli namespace --org acme --project ci migrate scratch --cancel`,
		Args: cobra.RangeArgs(1, 2),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			if cancel, _ := cmd.Flags().GetBool("cancel"); cancel {
				force, _ := cmd.Flags().GetBool("force")
				n, err := client.NamespaceMigrationCancel(c, args[0], rc, force)
				utils.Check(err)
				fmt.Printf("Migration of %s cancelled.\n", n.Ref)
				return
			}
			if len(args) != 2 {
				utils.Check(fmt.Errorf("the backend of destination is mandatory"))
			}
			del, _ := cmd.Flags().GetBool("delete-source")
			n, err := client.NamespaceMigrate(c, args[0], rc, args[1], del)
			utils.Check(err)
			fmt.Printf("Migration of %s to %s started: the namespace is read-only until the end.\n", n.Ref, args[1])
		},
	}
	cmd.Flags().Bool("delete-source", false, "Remove the files from the previous backend at the end")
	cmd.Flags().Bool("cancel", false, "Cancel a failed migration")
	cmd.Flags().Bool("force", false, "With --cancel: cancel also a running migration")
	return cmd
}

func newDeleteCommand(config *setting.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <namespace>",
		Short: "Delete a namespace with its files and aliases",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			utils.Check(client.NamespaceDelete(c, args[0], rc))
			fmt.Printf("Namespace %s deleted.\n", args[0])
		},
	}
}

func newFilesCommand(config *setting.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "files <namespace>",
		Short: "List the files of a namespace",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			files, err := client.NamespaceFiles(c, args[0], rc)
			utils.Check(err)
			for _, f := range files {
				fmt.Println(f)
			}
		},
	}
}

func newUploadCommand(config *setting.Config) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "upload <namespace> <file|dir> [<target-path>] [OPTIONS]",
		Short: "Upload a file or a directory to a namespace",
		Long: `Upload a file or a whole directory (recursively) to a namespace.

The files are stored under <target-path> (default "/"), the files of a
directory keep their path relative to the directory. An existing file
with the same name is replaced. Symlinks are never followed.

With --replace the target path is removed from the namespace before
the upload.

  $ mottainai-cli namespace --org acme --project ci upload ~/repo ./build /packages
`,
		Args: cobra.RangeArgs(2, 3),
		Run: func(cmd *cobra.Command, args []string) {
			upload, err := utils.NewUploadCommand(cmd, args)
			utils.Check(err)
			c, rc := utils.CreateRefClient(cmd, config)
			n, err := client.NamespaceResolve(c, args[0], rc)
			utils.Check(err)
			spec, err := loadSpec(cmd)
			utils.Check(err)
			if tarMode, _ := cmd.Flags().GetBool("tar"); tarMode || spec != nil {
				// A single tar stream (symlinks as links).
				fetcher := c.(*client.Fetcher)
				compression, _ := cmd.Flags().GetString("compression")
				if upload.Replace {
					utils.Check(upload.Remove(upload.Target))
				}
				tr := utils.StartTransfers(c, "upload")
				report, err := fetcher.UploadNamespaceArchiveTo(n.ID, upload.Source, upload.Target,
					compression, upload.Excludes, spec)
				tr.Close()
				utils.Check(err)
				fmt.Printf("Uploaded %d files (%d bytes), %d symlinks, %d filtered, %d skipped.\n",
					report.Files, report.Bytes, report.Symlinks, report.Filtered, len(report.Skipped))
				return
			}
			upload.Upload = func(fullpath, relativepath string) error {
				return c.UploadNamespaceFile(n.ID, fullpath, relativepath)
			}
			upload.UploadLink = func(relativepath, name, target string) error {
				return c.UploadNamespaceSymlink(n.ID, relativepath, name, target)
			}
			upload.Remove = func(target string) error {
				if strings.Trim(target, "/") == "" {
					files, err := client.NamespaceFiles(c, n.ID, rc)
					if err != nil || len(files) == 0 {
						return err
					}
					return client.NamespaceRemovePaths(c, n.ID, rc, files...)
				}
				return client.NamespaceRemovePaths(c, n.ID, rc, target)
			}
			tr := utils.StartTransfers(c, "upload")
			upload.Output = tr.Writer()
			code := upload.Run()
			tr.Close()
			os.Exit(code)
		},
	}
	utils.AddUploadFlags(cmd)
	cmd.Flags().Bool("tar", false, "Send the directory as a single tar stream")
	cmd.Flags().String("compression", "zstd", "Compression of the tar stream: none, gz, zstd, xz, bz2")
	cmd.Flags().String("spec", "", "Specfile of tar-formers (YAML/JSON) with the filters and the renames applied by the server (implies --tar)")
	return cmd
}

// loadSpec reads the specfile of the flag --spec (nil without the flag).
func loadSpec(cmd *cobra.Command) (*tfspecs.SpecFile, error) {
	file, _ := cmd.Flags().GetString("spec")
	if file == "" {
		return nil, nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return archive.ParseSpec(data)
}

func newRemoveCommand(config *setting.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <namespace> <path>...",
		Short: "Remove files or directories of a namespace",
		Args:  cobra.MinimumNArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			utils.Check(client.NamespaceRemovePaths(c, args[0], rc, args[1:]...))
			fmt.Println("Removed.")
		},
	}
}

func newDownloadCommand(config *setting.Config) *cobra.Command {
	var filters []string
	cmd := &cobra.Command{
		Use:   "download <namespace> <target> [OPTIONS]",
		Short: "Download the files of a namespace",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			c, _ := utils.CreateRefClient(cmd, config)
			spec, err := loadSpec(cmd)
			utils.Check(err)
			if tarMode, _ := cmd.Flags().GetBool("tar"); tarMode || spec != nil {
				compression, _ := cmd.Flags().GetString("compression")
				tr := utils.StartTransfers(c, "download")
				report, err := c.(*client.Fetcher).DownloadNamespaceArchive(args[0], args[1], compression, filters, spec)
				tr.Close()
				utils.Check(err)
				for _, s := range report.Skipped {
					fmt.Println("Skipped unsafe entry " + s)
				}
				fmt.Printf("Downloaded %d files (%d bytes), %d symlinks.\n", report.Files, report.Bytes, report.Symlinks)
				return
			}
			tr := utils.StartTransfers(c, "download")
			err = c.DownloadArtefactsFromNamespace(args[0], args[1], filters)
			tr.Close()
			utils.Check(err)
		},
	}
	cmd.Flags().StringArrayVarP(&filters, "filter", "f", []string{},
		"Regex of the files to download (repeatable)")
	cmd.Flags().Bool("tar", false, "Download the namespace as a single tar stream")
	cmd.Flags().String("compression", "zstd", "Compression of the tar stream: none, gz, zstd, xz, bz2")
	cmd.Flags().String("spec", "", "Specfile of tar-formers (YAML/JSON) with the filters and the renames applied by the server (implies --tar)")
	return cmd
}

func printReport(r *client.SyncReport) {
	fmt.Printf("%s -> %s: %d copied, %d deleted, %d unchanged, %d skipped",
		r.Source, r.Destination, len(r.Copied), len(r.Deleted), r.Unchanged, r.Skipped)
	if r.DryRun {
		fmt.Print(" (dry run)")
	}
	fmt.Println()
	for _, f := range r.Copied {
		fmt.Println("  + " + f)
	}
	for _, f := range r.Deleted {
		fmt.Println("  - " + f)
	}
}

func newPublishCommand(config *setting.Config, mode string) *cobra.Command {
	short := "Synchronize the namespace with the artefacts of a task (unchanged files are kept)"
	if mode == "append" {
		short = "Copy the artefacts of a task in the namespace"
	}
	return &cobra.Command{
		Use:   mode + " <namespace> <task-id>",
		Short: short,
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			var r *client.SyncReport
			var err error
			if mode == "append" {
				r, err = client.NamespaceAppend(c, args[0], rc, args[1])
			} else {
				r, err = client.NamespaceTag(c, args[0], rc, args[1])
			}
			utils.Check(err)
			printReport(r)
		},
	}
}

func newSyncCommand(config *setting.Config) *cobra.Command {
	var opts client.NamespaceSyncOptions
	cmd := &cobra.Command{
		Use:   "sync <namespace> <source-namespace> [OPTIONS]",
		Short: "Synchronize a namespace from another namespace",
		Long: `Synchronize a namespace from another namespace: the new and the changed
files are copied (the content is compared with the sha256), with --delete
the files not present in the source are removed. Only the changed files
are copied, so the sync could be executed periodically.`,
		Args: cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			opts.From = args[1]
			r, err := client.NamespaceSyncFrom(c, args[0], rc, opts)
			utils.Check(err)
			printReport(r)
		},
	}
	cmd.Flags().BoolVar(&opts.Delete, "delete", false, "Remove the files not present in the source")
	cmd.Flags().BoolVar(&opts.DryRun, "dry-run", false, "Show the changes without applying them")
	cmd.Flags().StringArrayVarP(&opts.Filters, "filter", "f", []string{}, "Regex of the files to sync (repeatable)")
	return cmd
}

func newCloneCommand(config *setting.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "clone <namespace> <source-namespace>",
		Short: "Mirror a namespace from another namespace (sync with delete)",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			r, err := client.NamespaceClone(c, args[0], rc, args[1])
			utils.Check(err)
			printReport(r)
		},
	}
}

func newAliasCommand(config *setting.Config) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "alias [command]",
		Short: "Manage the global aliases of the namespaces (<prefix>/direct/<alias>)",
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "list",
			Short: "List the aliases",
			Args:  cobra.NoArgs,
			Run: func(cmd *cobra.Command, args []string) {
				c, _ := utils.CreateRefClient(cmd, config)
				list, err := client.AliasList(c)
				utils.Check(err)
				for _, a := range list {
					fmt.Printf("%s -> %s\n", a.ID, a.Namespace)
				}
			},
		},
		&cobra.Command{
			Use:   "set <alias> <namespace>",
			Short: "Expose the namespace under /direct/<alias> (the alias is unique in the installation)",
			Args:  cobra.ExactArgs(2),
			Run: func(cmd *cobra.Command, args []string) {
				c, rc := utils.CreateRefClient(cmd, config)
				a, err := client.AliasSet(c, args[0], args[1], rc)
				utils.Check(err)
				fmt.Printf("Alias %s -> %s\n", a.ID, a.Namespace)
			},
		},
		&cobra.Command{
			Use:   "delete <alias>",
			Short: "Remove an alias",
			Args:  cobra.ExactArgs(1),
			Run: func(cmd *cobra.Command, args []string) {
				c, _ := utils.CreateRefClient(cmd, config)
				utils.Check(client.AliasDelete(c, args[0]))
				fmt.Printf("Alias %s removed.\n", args[0])
			},
		},
	)
	return cmd
}
