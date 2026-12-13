/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package utils

import (
	"strings"

	cobra "github.com/spf13/cobra"

	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

// Shell completion of the arguments (mottainai-cli completion
// bash|zsh|fish): the names are suggested by the autocomplete API of the
// server with the profile of the user. The errors give no suggestions.

// Completer suggests the values of an argument from the text typed and
// the previous arguments.
type Completer func(config *setting.Config, args []string, toComplete string) []string

// CompleteArgs returns the completion of the positional arguments: the
// completer of the position of the argument.
func CompleteArgs(config *setting.Config, completers ...Completer) cobra.CompletionFunc {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		if len(args) >= len(completers) || completers[len(args)] == nil {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return completers[len(args)](config, args, toComplete), cobra.ShellCompDirectiveNoFileComp
	}
}

func suggestClient(config *setting.Config) client.HttpClient {
	c, err := CreateClient(config)
	if err != nil {
		return nil
	}
	return c
}

// CompleteOrgs suggests the organizations of the user.
func CompleteOrgs(config *setting.Config, _ []string, toComplete string) []string {
	c := suggestClient(config)
	if c == nil {
		return nil
	}
	l, err := client.OrgSuggest(c, toComplete, 20, false)
	if err != nil {
		return nil
	}
	ans := []string{}
	for _, o := range l {
		ans = append(ans, o.Name+"\t"+o.Role)
	}
	return ans
}

// CompleteUsers suggests the users visible to the user (in community mode
// the managers get all the users).
func CompleteUsers(config *setting.Config, _ []string, toComplete string) []string {
	c := suggestClient(config)
	if c == nil {
		return nil
	}
	l, err := client.UserSuggest(c, toComplete, 20)
	if err != nil {
		return nil
	}
	ans := []string{}
	for _, u := range l {
		ans = append(ans, u.Name+"\t"+u.Email)
	}
	return ans
}

// CompleteProjects suggests the projects of the organization of the
// first argument.
func CompleteProjects(config *setting.Config, args []string, toComplete string) []string {
	c := suggestClient(config)
	if c == nil || len(args) == 0 {
		return nil
	}
	l, err := client.ProjectList(c, args[0])
	if err != nil {
		return nil
	}
	ans := []string{}
	for _, p := range l {
		if strings.HasPrefix(strings.ToLower(p.Name), strings.ToLower(toComplete)) {
			ans = append(ans, p.Name)
		}
	}
	return ans
}

// CompleteValues suggests fixed values (e.g. the roles).
func CompleteValues(values ...string) Completer {
	return func(_ *setting.Config, _ []string, toComplete string) []string {
		ans := []string{}
		for _, v := range values {
			if strings.HasPrefix(v, toComplete) {
				ans = append(ans, v)
			}
		}
		return ans
	}
}
