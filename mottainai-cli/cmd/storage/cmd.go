/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package storage

import (
	"fmt"
	"os"
	"strings"

	utils "github.com/MottainaiCI/mottainai-server/mottainai-cli/cmd/utils"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	cobra "github.com/spf13/cobra"
)

const refHelp = `
A storage is identified by its id, by its path or by a reference
relative to the project (--org/--project):

  org/<org>/_org/<name>                   storage of the organization
  org/<org>/<project>/<name>              storage of the project
  org/<org>/<project>/users/<user>/<name> storage of an user in the project
  users/<user>/<name>                     personal storage
  <name>                                  storage of the project
  ~/<name>, ~<user>/<name>                storage of an user in the project
  _org/<name>                             storage of the organization
  ~~/<name>                               your personal storage
`

func NewStorageCommand(config *setting.Config) *cobra.Command {
	var cmd = &cobra.Command{
		Use:   "storage [command] [OPTIONS]",
		Short: "Manage storages",
		Long:  "Manage storages." + refHelp,
	}
	utils.AddRefFlags(cmd)
	cmd.AddCommand(
		newListCommand(config),
		newShowCommand(config),
		newCreateCommand(config),
		newUpdateCommand(config),
		newProjectsCommand(config),
		newCloneCommand(config),
		newDeleteCommand(config),
		newFilesCommand(config),
		newUploadCommand(config),
		newRemoveCommand(config),
		newDownloadCommand(config),
	)
	return cmd
}

func newListCommand(config *setting.Config) *cobra.Command {
	var f client.StorageFilter
	var jsonOut bool
	cmd := &cobra.Command{
		Use:   "list [OPTIONS]",
		Short: "List the storages visible to the user",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			f.Org, f.Project = rc.Org, rc.Project
			list, err := client.StorageList(c, f)
			utils.Check(err)
			if jsonOut {
				utils.PrintJSON(list)
				return
			}
			table := ui.NewTable("Path", "Id", "Scope", "Permission", "Owner tasks only")
			for _, s := range list {
				table.Append(s.Path, s.ID, s.Scope, s.Permission, fmt.Sprint(s.OwnerTasksOnly))
			}
			table.Render()
		},
	}
	cmd.Flags().StringVar(&f.Scope, "scope", "", "Filter by scope (org, project, user, personal)")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "JSON output")
	return cmd
}

func newShowCommand(config *setting.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "show <storage>",
		Short: "Show a storage",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			s, err := client.StorageResolve(c, args[0], rc)
			utils.Check(err)
			utils.PrintJSON(s)
		},
	}
}

func specFlags(cmd *cobra.Command, spec *client.StorageSpec) {
	cmd.Flags().StringVar(&spec.Scope, "scope", "", "Scope: org, project, user (default with --project), personal (default without --org)")
	cmd.Flags().StringVar(&spec.Owner, "owner", "", "User of the storage (managers only)")
	cmd.Flags().StringVar(&spec.Description, "description", "", "Description")
	cmd.Flags().StringSliceVar(&spec.Projects, "allow-project", []string{}, "Projects of the organization allowed to use the storage")
	cmd.Flags().Bool("owner-tasks-only", true, "Only the tasks of the owner use the storage (user and personal scopes)")
}

func newCreateCommand(config *setting.Config) *cobra.Command {
	var spec client.StorageSpec
	cmd := &cobra.Command{
		Use:   "create <name> [OPTIONS]",
		Short: "Create a storage",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			spec.Organization, spec.Project, spec.Name = rc.Org, rc.Project, args[0]
			if cmd.Flags().Changed("owner-tasks-only") {
				v, _ := cmd.Flags().GetBool("owner-tasks-only")
				spec.OwnerTasksOnly = &v
			}
			s, err := client.StorageCreate(c, spec)
			utils.Check(err)
			fmt.Printf("Storage %s created (%s).\n", s.Path, s.ID)
		},
	}
	specFlags(cmd, &spec)
	return cmd
}

func newUpdateCommand(config *setting.Config) *cobra.Command {
	var description string
	cmd := &cobra.Command{
		Use:   "update <storage> [OPTIONS]",
		Short: "Update description and reservation of a storage",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			u := client.StorageUpdate{}
			if cmd.Flags().Changed("description") {
				u.Description = &description
			}
			if cmd.Flags().Changed("owner-tasks-only") {
				v, _ := cmd.Flags().GetBool("owner-tasks-only")
				u.OwnerTasksOnly = &v
			}
			s, err := client.StorageUpdateOptions(c, args[0], rc, u)
			utils.Check(err)
			utils.PrintJSON(s)
		},
	}
	cmd.Flags().StringVar(&description, "description", "", "Description")
	cmd.Flags().Bool("owner-tasks-only", true, "Only the tasks of the owner use the storage")
	return cmd
}

func newProjectsCommand(config *setting.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "projects <storage> [<project>...]",
		Short: "Set the projects of the organization allowed to use the storage",
		Args:  cobra.MinimumNArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			s, err := client.StorageSetProjects(c, args[0], rc, args[1:])
			utils.Check(err)
			fmt.Printf("Storage %s: projects %s\n", s.Path, strings.Join(s.Projects, ", "))
		},
	}
}

func newCloneCommand(config *setting.Config) *cobra.Command {
	var spec client.StorageSpec
	var name string
	cmd := &cobra.Command{
		Use:   "clone <storage> <target-project> [OPTIONS]",
		Short: "Clone a storage in another project of the organization",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			spec.Project, spec.Name = args[1], name
			if spec.Scope == "" {
				spec.Scope = "project"
			}
			s, r, err := client.StorageClone(c, args[0], rc, spec)
			utils.Check(err)
			fmt.Printf("Storage %s created (%s): %d files copied.\n", s.Path, s.ID, len(r.Copied))
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Name of the new storage (default the name of the source)")
	specFlags(cmd, &spec)
	return cmd
}

func newDeleteCommand(config *setting.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <storage>",
		Short: "Delete a storage with its files",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			utils.Check(client.StorageDelete(c, args[0], rc))
			fmt.Printf("Storage %s deleted.\n", args[0])
		},
	}
}

func newFilesCommand(config *setting.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "files <storage>",
		Short: "List the files of a storage",
		Args:  cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			files, err := client.StorageFiles(c, args[0], rc)
			utils.Check(err)
			for _, f := range files {
				fmt.Println(f)
			}
		},
	}
}

func newUploadCommand(config *setting.Config) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "upload <storage> <file|dir> [<target-path>] [OPTIONS]",
		Short: "Upload a file or a directory to a storage",
		Args:  cobra.RangeArgs(2, 3),
		Run: func(cmd *cobra.Command, args []string) {
			upload, err := utils.NewUploadCommand(cmd, args)
			utils.Check(err)
			c, rc := utils.CreateRefClient(cmd, config)
			s, err := client.StorageResolve(c, args[0], rc)
			utils.Check(err)
			upload.Upload = func(fullpath, relativepath string) error {
				return c.UploadStorageFile(s.ID, fullpath, relativepath)
			}
			upload.UploadLink = func(relativepath, name, target string) error {
				return c.UploadStorageSymlink(s.ID, relativepath, name, target)
			}
			upload.Remove = func(target string) error {
				if strings.Trim(target, "/") == "" {
					files, err := client.StorageFiles(c, s.ID, rc)
					if err != nil || len(files) == 0 {
						return err
					}
					return client.StorageRemovePaths(c, s.ID, rc, files...)
				}
				return client.StorageRemovePaths(c, s.ID, rc, target)
			}
			tr := utils.StartTransfers(c, "upload")
			upload.Output = tr.Writer()
			code := upload.Run()
			tr.Close()
			os.Exit(code)
		},
	}
	utils.AddUploadFlags(cmd)
	return cmd
}

func newRemoveCommand(config *setting.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "remove <storage> <path>...",
		Short: "Remove files or directories of a storage",
		Args:  cobra.MinimumNArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			c, rc := utils.CreateRefClient(cmd, config)
			utils.Check(client.StorageRemovePaths(c, args[0], rc, args[1:]...))
			fmt.Println("Removed.")
		},
	}
}

func newDownloadCommand(config *setting.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "download <storage> <target>",
		Short: "Download the files of a storage",
		Args:  cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			c, _ := utils.CreateRefClient(cmd, config)
			tr := utils.StartTransfers(c, "download")
			err := c.DownloadArtefactsFromStorage(args[0], args[1])
			tr.Close()
			utils.Check(err)
		},
	}
}
