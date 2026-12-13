/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package org

import (
	"encoding/json"
	"fmt"
	"html"
	"os"
	"strconv"
	"strings"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	cobra "github.com/spf13/cobra"
	yamlv3 "gopkg.in/yaml.v3"
	yaml "sigs.k8s.io/yaml"
)

// specFlags reads the specification of a provider: a YAML/JSON file
// (-f) and the values --set key=value (typed as YAML scalars) and
// --set-file key=path (content of the file, e.g. a private key).
type specFlags struct {
	file    string
	sets    []string
	setFile []string
}

func (s *specFlags) add(cmd *cobra.Command) {
	f := cmd.Flags()
	f.StringVarP(&s.file, "file", "f", "", "Specification of the provider (YAML or JSON)")
	f.StringArrayVar(&s.sets, "set", nil, "Value of the specification (key=value, repeatable)")
	f.StringArrayVar(&s.setFile, "set-file", nil, "Value read from a file (key=path, repeatable)")
}

func (s *specFlags) spec() map[string]interface{} {
	ans := map[string]interface{}{}
	if s.file != "" {
		data, err := os.ReadFile(s.file)
		Fail(err)
		j, err := yaml.YAMLToJSON(data)
		Fail(err)
		Fail(json.Unmarshal(j, &ans))
	}
	for _, kv := range s.sets {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			Fail(fmt.Errorf("invalid --set %s (key=value)", kv))
		}
		var val interface{} = v
		if yamlv3.Unmarshal([]byte(v), &val) != nil {
			val = v
		}
		ans[k] = val
	}
	for _, kv := range s.setFile {
		k, path, ok := strings.Cut(kv, "=")
		if !ok {
			Fail(fmt.Errorf("invalid --set-file %s (key=path)", kv))
		}
		data, err := os.ReadFile(path)
		Fail(err)
		ans[k] = strings.TrimRight(string(data), "\n")
	}
	return ans
}

// printBrowserStep shows the step of a browser flow: a GET is an URL to
// open, a POST is written as an HTML page that submits the form.
func printBrowserStep(step *client.BrowserStep) {
	if step == nil {
		return
	}
	if step.Method != "POST" {
		fmt.Println("Open in the browser:\n  " + step.URL)
		return
	}
	var b strings.Builder
	b.WriteString(`<!doctype html><html><body onload="document.forms[0].submit()"><form method="post" action="` +
		html.EscapeString(step.URL) + `">`)
	for k, v := range step.Fields {
		b.WriteString(`<input type="hidden" name="` + html.EscapeString(k) + `" value="` + html.EscapeString(v) + `">`)
	}
	b.WriteString(`<noscript><button type="submit">Continue</button></noscript></form></body></html>`)
	f, err := os.CreateTemp("", "mottainai-integration-*.html")
	Fail(err)
	_, err = f.WriteString(b.String())
	f.Close()
	Fail(err)
	fmt.Println("Open in the browser to continue on the platform:\n  file://" + f.Name())
}

func newIntegrationsCommand(config *setting.Config) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "integrations [command] [OPTIONS]",
		Aliases: []string{"integration", "int"},
		Short:   "Manage the integrations (SCM providers) of an organization (managers)",
		Long: `An integration connects the organization to a source code platform (e.g.
github-app: Mottainai as GitHub App). It's distinct from the OAuth
providers used for the login. The connections (e.g. the installations of
a GitHub App) are linked by a manager with a browser flow; only the
repositories mapped to a project create tasks.

  $ mottainai-cli org integrations providers
  $ mottainai-cli org integrations create acme github-app --set name=acme-ci --set github_org=acme-gh
  $ mottainai-cli org integrations create acme github-app --set mode=import --set app_id=123 \
      --set slug=acme-ci --set client_id=Iv1.x --set-file client_secret=cs \
      --set-file private_key=app.pem --set-file webhook_secret=wh
  $ mottainai-cli org integrations connect acme github-app <id>
  $ mottainai-cli org integrations repos acme github-app <id> <connection>
  $ mottainai-cli org integrations map acme github-app <id> <connection> acme-gh/site=web
`,
	}

	providers := &cobra.Command{
		Use: "providers", Short: "List the SCM providers of the server", Args: cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			l, err := client.IntegrationProviders(newClient(config))
			Fail(err)
			t := ui.NewTable("Provider", "Label")
			for _, p := range l {
				t.Append(p.Type, p.Label)
			}
			t.Render()
		},
	}

	list := &cobra.Command{
		Use: "list <org>", Short: "List the integrations", Args: cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			l, err := client.IntegrationList(newClient(config), args[0])
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(l)
				return
			}
			t := ui.NewTable("Provider", "ID", "Name", "Status", "Connections", "Created by")
			for _, i := range l {
				t.Append(i.Provider, i.ID, i.Name, i.Status, strconv.Itoa(i.Connections), i.CreatedBy)
			}
			t.Render()
		},
	}

	show := &cobra.Command{
		Use: "show <org> <provider> <id>", Short: "Show an integration with the URLs to configure", Args: cobra.ExactArgs(3),
		Run: func(cmd *cobra.Command, args []string) {
			i, err := client.IntegrationShow(newClient(config), args[0], args[1], args[2])
			Fail(err)
			PrintJSON(i)
		},
	}

	var createSpec specFlags
	create := &cobra.Command{
		Use: "create <org> <provider>", Short: "Create an integration (specification of the provider)", Args: cobra.ExactArgs(2),
		Run: func(cmd *cobra.Command, args []string) {
			r, err := client.IntegrationCreate(newClient(config), args[0], args[1], createSpec.spec())
			Fail(err)
			fmt.Printf("Integration %s %s (%s).\n", r.Integration.Provider, r.Integration.ID, r.Integration.Status)
			for k, v := range r.Integration.URLs {
				fmt.Printf("  %s URL: %s\n", k, v)
			}
			printBrowserStep(r.Browser)
		},
	}
	createSpec.add(create)

	var updateSpec specFlags
	update := &cobra.Command{
		Use: "update <org> <provider> <id>", Short: "Update an integration", Args: cobra.ExactArgs(3),
		Run: func(cmd *cobra.Command, args []string) {
			i, err := client.IntegrationUpdate(newClient(config), args[0], args[1], args[2], updateSpec.spec())
			Fail(err)
			PrintJSON(i)
		},
	}
	updateSpec.add(update)

	del := &cobra.Command{
		Use: "delete <org> <provider> <id>", Short: "Remove an integration from Mottainai", Args: cobra.ExactArgs(3),
		Run: func(cmd *cobra.Command, args []string) {
			Fail(client.IntegrationDelete(newClient(config), args[0], args[1], args[2]))
			fmt.Println("Integration removed.")
		},
	}

	connect := &cobra.Command{
		Use: "connect <org> <provider> <id>", Short: "Link a connection (browser flow)", Args: cobra.ExactArgs(3),
		Run: func(cmd *cobra.Command, args []string) {
			step, err := client.IntegrationConnect(newClient(config), args[0], args[1], args[2])
			Fail(err)
			printBrowserStep(step)
		},
	}

	conns := &cobra.Command{
		Use: "connections <org> <provider> <id>", Short: "List the connections", Args: cobra.ExactArgs(3),
		Run: func(cmd *cobra.Command, args []string) {
			l, err := client.IntegrationConnections(newClient(config), args[0], args[1], args[2])
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(l)
				return
			}
			t := ui.NewTable("Connection", "Account", "Type", "Linked by", "External login", "Verified", "Suspended", "Mapped repos")
			t.ColorStatus = false
			for _, c := range l {
				t.Append(c.ID, c.Account, c.AccountType, c.LinkedBy, c.ExternalLogin, strconv.FormatBool(c.Verified),
					strconv.FormatBool(c.Suspended), strconv.Itoa(len(c.Repositories)))
			}
			t.Render()
		},
	}

	repos := &cobra.Command{
		Use: "repos <org> <provider> <id> <connection>", Short: "Repositories of a connection and their projects", Args: cobra.ExactArgs(4),
		Run: func(cmd *cobra.Command, args []string) {
			l, err := client.IntegrationRepos(newClient(config), args[0], args[1], args[2], args[3])
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(l)
				return
			}
			t := ui.NewTable("Repository", "Project", "Filter", "Mapped", "Available")
			t.ColorStatus = false
			for _, r := range l {
				t.Append(r.Repo, r.Project, r.Filter, strconv.FormatBool(r.Mapped), strconv.FormatBool(r.Available))
			}
			t.Render()
		},
	}

	var filters []string
	mapCmd := &cobra.Command{
		Use:   "map <org> <provider> <id> <connection> [owner/repo=project]...",
		Short: "Replace the mapping of the repositories (no mappings: none creates tasks)",
		Args:  cobra.MinimumNArgs(4),
		Run: func(cmd *cobra.Command, args []string) {
			flt := map[string]string{}
			for _, fv := range filters {
				k, v, ok := strings.Cut(fv, "=")
				if !ok {
					Fail(fmt.Errorf("invalid filter %s (owner/repo=regex)", fv))
				}
				flt[k] = v
			}
			var specs []client.IntegrationRepo
			for _, a := range args[4:] {
				k, v, ok := strings.Cut(a, "=")
				if !ok {
					Fail(fmt.Errorf("invalid mapping %s (owner/repo=project)", a))
				}
				specs = append(specs, client.IntegrationRepo{Repo: k, Project: v, Filter: flt[k]})
			}
			Fail(client.IntegrationSetRepos(newClient(config), args[0], args[1], args[2], args[3], specs))
			fmt.Printf("%d repositories mapped.\n", len(specs))
		},
	}
	mapCmd.Flags().StringArrayVar(&filters, "filter", nil, "Ref filter of a repository (owner/repo=regex, repeatable)")

	disconnect := &cobra.Command{
		Use: "disconnect <org> <provider> <id> <connection>", Short: "Unlink a connection", Args: cobra.ExactArgs(4),
		Run: func(cmd *cobra.Command, args []string) {
			Fail(client.IntegrationDisconnect(newClient(config), args[0], args[1], args[2], args[3]))
			fmt.Println("Connection unlinked.")
		},
	}

	for _, c := range []*cobra.Command{list, conns, repos} {
		c.Flags().Bool("json", false, "JSON output")
	}
	cmd.AddCommand(providers, list, show, create, update, del, connect, conns, repos, mapCmd, disconnect)
	return cmd
}
