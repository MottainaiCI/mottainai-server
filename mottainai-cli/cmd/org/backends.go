/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package org

import (
	"strings"

	cobra "github.com/spf13/cobra"

	"github.com/MottainaiCI/mottainai-server/mottainai-cli/ui"
	client "github.com/MottainaiCI/mottainai-server/pkg/client"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

func newNamespaceBackendsCommand(config *setting.Config) *cobra.Command {
	var backends []string
	var def string
	cmd := &cobra.Command{
		Use:   "namespace-backends <org>",
		Short: "Backends of the namespaces usable by the organization",
		Long: `Show the backends of the namespaces usable by the organization (the
backends of the creation of a namespace). The superadmins set them with
--set (only the default backend when not set) and the default backend of
the namespaces created without backend with --default.

  $ mottainai-cli org namespace-backends acme
  $ mottainai-cli org namespace-backends acme --set default --set public --default public`,
		Args: cobra.ExactArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			c := newClient(config)
			var l []client.BackendInfo
			var err error
			if cmd.Flags().Changed("set") || cmd.Flags().Changed("default") {
				l, err = client.OrgSetNamespaceBackends(c, args[0], backends, def)
			} else {
				l, err = client.OrgNamespaceBackends(c, args[0])
			}
			Fail(err)
			if isJSON(cmd) {
				PrintJSON(l)
				return
			}
			t := ui.NewTable("Name", "Type", "Default", "Presign", "Managed buckets", "Public direct", "External buckets")
			for _, b := range l {
				ext := []string{}
				for _, e := range b.ExternalBuckets {
					n := e.Name
					if e.Public {
						n += " (public)"
					}
					ext = append(ext, n)
				}
				presign := ""
				if b.Presign {
					presign = "yes"
					if b.PresignSTS {
						presign = "sts"
					}
				}
				t.Append(b.Name, b.Type, yesNo(b.Default), presign, yesNo(b.ManagedBuckets),
					yesNo(b.PublicDirect), strings.Join(ext, ", "))
			}
			t.Render()
		},
	}
	cmd.Flags().StringArrayVar(&backends, "set", nil, "Set the backends of the organization (superadmins, repeatable)")
	cmd.Flags().StringVar(&def, "default", "", "Default backend of the namespaces of the organization (superadmins)")
	cmd.Flags().Bool("json", false, "JSON output")
	return cmd
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return ""
}
