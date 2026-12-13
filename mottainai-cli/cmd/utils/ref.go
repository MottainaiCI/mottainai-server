/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package utils

import (
	"encoding/json"
	"fmt"
	"os"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
)

// AddRefFlags adds the flags --org and --project used to resolve the
// relative references of namespaces and storages.
func AddRefFlags(cmd *cobra.Command) {
	cmd.PersistentFlags().String("org", "", "Organization of the relative references")
	cmd.PersistentFlags().String("project", "", "Project of the relative references")
}

// RefContext returns the context of the flags --org and --project.
func RefContext(cmd *cobra.Command) client.RefContext {
	org, _ := cmd.Flags().GetString("org")
	project, _ := cmd.Flags().GetString("project")
	return client.RefContext{Org: org, Project: project}
}

// CreateRefClient creates the client with the context of the
// references.
func CreateRefClient(cmd *cobra.Command, config *setting.Config) (client.HttpClient, client.RefContext) {
	c, err := CreateClient(config)
	Check(err)
	rc := RefContext(cmd)
	c.SetRefContext(rc)
	return c, rc
}

// Check prints the error and exits.
func Check(err error) {
	if err != nil {
		fmt.Println(err.Error())
		os.Exit(1)
	}
}

// PrintJSON prints the object as indented JSON.
func PrintJSON(v interface{}) {
	data, err := json.MarshalIndent(v, "", "  ")
	Check(err)
	fmt.Println(string(data))
}
