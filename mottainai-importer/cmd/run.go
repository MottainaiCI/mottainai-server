/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package cmd

import (
	"fmt"
	"os"

	"github.com/MottainaiCI/mottainai-server/pkg/mottainai"
	s "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"github.com/spf13/cobra"
)

func newRunCommand(config *s.Config) *cobra.Command {

	var cmd = &cobra.Command{
		Use:     "run [OPTIONS]",
		Aliases: []string{"r"},
		Short:   "Importer Mottainai Database",
		Args:    cobra.OnlyValidArgs,
		PreRun: func(cmd *cobra.Command, args []string) {
			targetDir, _ := cmd.Flags().GetString("target-dir")
			if targetDir == "" {
				fmt.Println("Invalid target-dir parameter.")
				os.Exit(1)
			}
		},
		Run: func(cmd *cobra.Command, args []string) {

			targetDir, _ := cmd.Flags().GetString("target-dir")

			m := mottainai.NewImporter(config)
			err := m.Import(targetDir)
			if err != nil {
				fmt.Println(err)
				os.Exit(1)
			}
			fmt.Println("All done.")
		},
	}

	flags := cmd.Flags()
	flags.String("target-dir", "",
		"Specify path of the directory where retrieve the backup data.")

	return cmd
}
