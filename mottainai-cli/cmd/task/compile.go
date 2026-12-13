/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package task

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	template "github.com/MottainaiCI/lxd-compose/pkg/template"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	cobra "github.com/spf13/cobra"
)

func newCompileCommand(config *setting.Config) *cobra.Command {
	var values []string

	var cmd = &cobra.Command{
		Use:   "compile <template.tmpl> -s foo=1 -s foo=2 [-o task.yaml] [-l values.yaml]",
		Short: "compile a template to a task",
		//		Args:  cobra.RangeArgs(1, 1),
		Run: func(cmd *cobra.Command, args []string) {
			if len(args) == 0 {
				fmt.Println("Not enough arguments to compile")
				os.Exit(1)
			}

			va := map[string]interface{}{}

			for _, v := range values {
				item := strings.Split(v, "=")
				if len(item) == 0 {
					fmt.Println("Invalid value: ", item)
					os.Exit(1)
				}
				va[item[0]] = strings.Join(item[1:], "=")
			}

			templ := template.NewTemplate()
			templ.Values = va

			vFile, err := cmd.Flags().GetString("load")
			if err != nil {
				fmt.Println("Error loading values file: ", err.Error())
				os.Exit(1)
			}

			if vFile != "" {
				err := templ.LoadValuesFromFile(vFile)
				if err != nil {
					fmt.Println("Error loading values from file: ", err.Error())
					return
				}
			}

			compiled, err := templ.DrawFromFile(args[0])
			if err != nil {
				fmt.Println("Error compiling template: ", err.Error())
				os.Exit(1)
			}

			oFile, err := cmd.Flags().GetString("output")
			if err != nil || oFile == "" {
				fmt.Println(compiled)
				return
			}

			dir := filepath.Dir(oFile)
			os.MkdirAll(dir, 0740)

			f, err := os.Create(oFile)
			if err != nil {
				fmt.Println("Error creating output file: ", err.Error())
				os.Exit(1)
			}
			defer f.Close()

			bytesConsumed, err := f.WriteString(compiled)
			if err != nil {
				fmt.Println("Error writing to output file: ", err.Error())
				os.Exit(1)
			}

			fmt.Printf("wrote %d bytes\n", bytesConsumed)
			f.Sync()
		},
	}

	cmd.Flags().StringP("load", "l", "", "values file")
	cmd.Flags().StringP("output", "o", "", "output file")
	cmd.Flags().StringArrayVarP(&values, "set", "s", []string{}, "")
	return cmd
}
