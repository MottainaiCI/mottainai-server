/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

// Package quotas is the API of the quotas of organizations and
// namespaces. The superadmins set the quotas of the organizations, the
// managers of the organization (and the superadmins) the quotas of the
// namespaces; the managers see the usage.
package quotas

import (
	"context"
	"errors"
	"net/http"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	v1 "github.com/MottainaiCI/mottainai-server/pkg/api/schema/v1"
	common "github.com/MottainaiCI/mottainai-server/pkg/api/v1/common"
	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	namespace "github.com/MottainaiCI/mottainai-server/pkg/namespace"
	organization "github.com/MottainaiCI/mottainai-server/pkg/organization"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	quota "github.com/MottainaiCI/mottainai-server/pkg/quota"

	echo "github.com/labstack/echo/v5"
)

// ErrDisabled is returned when the quotas are disabled.
var ErrDisabled = echo.NewHTTPError(http.StatusServiceUnavailable, "quotas disabled (storage.quota.enable)")

// Register registers the routes of the quotas.
func Register(h *api.Handler) {
	g := h.Group()
	o := v1.Schema.GetOrganizationRoute
	o("quota_show_all").ToEcho(g, ListOrg(h), common.SignIn)
	o("quota_set").ToEcho(g, SetOrg(h), common.SignIn, common.Admin)
	o("quota_delete").ToEcho(g, DeleteOrg(h), common.SignIn, common.Admin)

	n := v1.Schema.GetNamespaceRoute
	n("quota").ToEcho(g, ShowNamespace(h), common.SignIn)
	n("quota_set").ToEcho(g, SetNamespace(h), common.SignIn)
	n("quota_delete").ToEcho(g, DeleteNamespace(h), common.SignIn)
}

// LimitSpec is the limit of a quota (e.g. "50G", "512MiB", bytes; "0"
// removes the limit but keeps the accounting).
type LimitSpec struct {
	Limit string `json:"limit"`
}

func managedOrg(h *api.Handler, c *echo.Context) (*organization.Organization, error) {
	a := common.Actor(c)
	org, err := h.Manager().GetOrganization(c.Param("org"))
	if err != nil {
		return nil, err
	}
	if !a.CanManageOrgScope(org.ID) || (!a.SysAdmin && !org.IsManager(a.ID)) {
		return nil, orgmanager.ErrForbidden
	}
	return org, nil
}

func area(c *echo.Context) (blobstore.Area, error) {
	switch a := blobstore.Area(c.Param("area")); a {
	case blobstore.AreaNamespaces, blobstore.AreaStorages, blobstore.AreaArtefacts:
		return a, nil
	}
	return "", echo.NewHTTPError(http.StatusBadRequest, "invalid area (namespaces, storages, artefacts)")
}

// ListOrg returns the quotas of the organization and of its namespaces
// with the usage (managers).
//
// GET /api/v1/orgs/:org/quotas
func ListOrg(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if h.Core.Quotas == nil {
			return common.Error(c, ErrDisabled)
		}
		org, err := managedOrg(h, c)
		if err != nil {
			return common.Error(c, err)
		}
		return common.Reply(c, h.Core.Quotas.List(c.Request().Context(), org.ID), nil)
	}
}

// SetOrg sets the quota of the directory of the organization in an area
// (superadmin).
//
// PUT /api/v1/orgs/:org/quotas/:area {"limit": "50G"}
func SetOrg(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if h.Core.Quotas == nil {
			return common.Error(c, ErrDisabled)
		}
		spec, err := common.BindJSON[LimitSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		limit, err := quota.ParseSize(spec.Limit)
		if err != nil {
			return common.Error(c, echo.NewHTTPError(http.StatusBadRequest, err.Error()))
		}
		ar, err := area(c)
		if err != nil {
			return common.Error(c, err)
		}
		org, err := h.Manager().GetOrganization(c.Param("org"))
		if err != nil {
			return common.Error(c, err)
		}
		q := &quota.Quota{Kind: quota.KindOrg, Ref: org.ID, OrgID: org.ID, Area: ar,
			Path: quota.OrgPath(ar, org.Name), LimitBytes: limit, UpdatedBy: common.Actor(c).ID}
		if err := h.Core.Quotas.Set(c.Request().Context(), q); err != nil {
			return common.Error(c, err)
		}
		return common.Reply(c, h.Core.Quotas.Usage(c.Request().Context(), q), nil)
	}
}

// DeleteOrg removes the quota of the organization in an area
// (superadmin).
//
// DELETE /api/v1/orgs/:org/quotas/:area
func DeleteOrg(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if h.Core.Quotas == nil {
			return common.Error(c, ErrDisabled)
		}
		ar, err := area(c)
		if err != nil {
			return common.Error(c, err)
		}
		org, err := h.Manager().GetOrganization(c.Param("org"))
		if err != nil {
			return common.Error(c, err)
		}
		return common.Reply(c, nil, h.Core.Quotas.Remove(c.Request().Context(), ar, quota.OrgPath(ar, org.Name)))
	}
}

func nsOf(h *api.Handler, c *echo.Context, need acl.Perm) (*namespace.Namespace, error) {
	return h.Manager().Namespace(common.Actor(c), c.Param("id"), orgmanager.RefContext{}, need)
}

// ShowNamespace returns the quota of the namespace with the usage (read
// permission).
//
// GET /api/v1/namespaces/:id/quota
func ShowNamespace(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if h.Core.Quotas == nil {
			return common.Error(c, ErrDisabled)
		}
		n, err := nsOf(h, c, acl.PermRead)
		if err != nil {
			return common.Error(c, err)
		}
		q, err := h.Core.Quotas.Get(blobstore.AreaNamespaces, n.Path)
		if err != nil {
			return common.Error(c, err)
		}
		if q == nil {
			return common.Error(c, orgmanager.ErrNotFound)
		}
		return common.Reply(c, h.Core.Quotas.Usage(c.Request().Context(), q), nil)
	}
}

// canSetNamespaceQuota returns nil if the actor manages the organization
// of the namespace.
func canSetNamespaceQuota(h *api.Handler, c *echo.Context, n *namespace.Namespace) error {
	a := common.Actor(c)
	if a.SysAdmin {
		return nil
	}
	org, err := h.DB().Driver.GetOrganization(n.OrgID)
	if err != nil || !a.CanManageOrgScope(n.OrgID) || !org.IsManager(a.ID) {
		return orgmanager.ErrForbidden
	}
	return nil
}

// SetNamespace sets the quota of the namespace (managers of the
// organization).
//
// PUT /api/v1/namespaces/:id/quota {"limit": "10G"}
func SetNamespace(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if h.Core.Quotas == nil {
			return common.Error(c, ErrDisabled)
		}
		spec, err := common.BindJSON[LimitSpec](c)
		if err != nil {
			return common.Error(c, err)
		}
		limit, err := quota.ParseSize(spec.Limit)
		if err != nil {
			return common.Error(c, echo.NewHTTPError(http.StatusBadRequest, err.Error()))
		}
		n, err := nsOf(h, c, acl.PermRead)
		if err != nil {
			return common.Error(c, err)
		}
		if err := canSetNamespaceQuota(h, c, n); err != nil {
			return common.Error(c, err)
		}
		q, err := ApplyNamespace(c.Request().Context(), h, n, limit, common.Actor(c).ID)
		if err != nil {
			return common.Error(c, err)
		}
		return common.Reply(c, h.Core.Quotas.Usage(c.Request().Context(), q), nil)
	}
}

// DeleteNamespace removes the quota of the namespace.
//
// DELETE /api/v1/namespaces/:id/quota
func DeleteNamespace(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		if h.Core.Quotas == nil {
			return common.Error(c, ErrDisabled)
		}
		n, err := nsOf(h, c, acl.PermRead)
		if err != nil {
			return common.Error(c, err)
		}
		if err := canSetNamespaceQuota(h, c, n); err != nil {
			return common.Error(c, err)
		}
		return common.Reply(c, nil, h.Core.Quotas.Remove(c.Request().Context(), blobstore.AreaNamespaces, n.Path))
	}
}

// ApplyNamespace sets the quota of a namespace.
func ApplyNamespace(ctx context.Context, h *api.Handler, n *namespace.Namespace, limit int64, by string) (*quota.Quota, error) {
	q := &quota.Quota{Kind: quota.KindNamespace, Ref: n.ID, OrgID: n.OrgID,
		Area: blobstore.AreaNamespaces, Path: n.Path, LimitBytes: limit, UpdatedBy: by}
	return q, h.Core.Quotas.Set(ctx, q)
}

// OnOrganizationCreated applies the default quotas of the organizations.
func OnOrganizationCreated(ctx context.Context, h *api.Handler, org *organization.Organization) error {
	m := h.Core.Quotas
	if m == nil || m.Defaults.OrgBytes <= 0 {
		return nil
	}
	for _, ar := range m.Defaults.OrgAreas {
		q := &quota.Quota{Kind: quota.KindOrg, Ref: org.ID, OrgID: org.ID, Area: ar,
			Path: quota.OrgPath(ar, org.Name), LimitBytes: m.Defaults.OrgBytes}
		if err := m.Set(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

// OnNamespaceCreated applies the default quota of the namespaces: it's
// called before the creation of the directory (the providers could
// create a dataset or a subvolume).
func OnNamespaceCreated(ctx context.Context, h *api.Handler, n *namespace.Namespace) error {
	m := h.Core.Quotas
	if m == nil || m.Defaults.NamespaceBytes <= 0 {
		return nil
	}
	_, err := ApplyNamespace(ctx, h, n, m.Defaults.NamespaceBytes, "")
	return err
}

// OnDeleted removes the quotas (and the datasets/subvolumes) of an
// organization or a namespace before the delete of its data.
func OnDeleted(ctx context.Context, h *api.Handler, kind, ref string) error {
	if h.Core.Quotas == nil {
		return nil
	}
	err := h.Core.Quotas.DestroyByRef(ctx, kind, ref)
	if errors.Is(err, quota.ErrNotEmpty) {
		return nil
	}
	return err
}
