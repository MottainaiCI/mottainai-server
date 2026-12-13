/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package apiv1

import (
	"net/url"
	"path"
	"strings"

	acl "github.com/MottainaiCI/mottainai-server/pkg/acl"
	api "github.com/MottainaiCI/mottainai-server/pkg/api"
	blobstore "github.com/MottainaiCI/mottainai-server/pkg/blobstore"
	context "github.com/MottainaiCI/mottainai-server/pkg/context"
	layout "github.com/MottainaiCI/mottainai-server/pkg/layout"
	namespace "github.com/MottainaiCI/mottainai-server/pkg/namespace"
	orgmanager "github.com/MottainaiCI/mottainai-server/pkg/orgmanager"
	project "github.com/MottainaiCI/mottainai-server/pkg/project"
	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
	static "github.com/MottainaiCI/mottainai-server/pkg/static"
)

// Paths of the file server (outside of the API: they are the URLs
// published behind the CDN).
const (
	ArtefactsPath  = "/artefact"
	NamespacesPath = "/namespace"
	StoragesPath   = "/storage"
	DirectPath     = "/direct"
)

// InitFiles registers the routes of the files of artefacts,
// namespaces, storages, aliases and the public files of the web UI.
func InitFiles(h *api.Handler) {
	f := &files{h: h}
	if h.Backend().Type() != blobstore.BackendDir {
		// The build logs are always on the local artefact path.
		f.localLogs = blobstore.NewDirBackend(map[blobstore.Area]string{
			blobstore.AreaArtefacts: h.Config().GetStorage().ArtefactPath,
		})
	}

	h.App.GET(ArtefactsPath+"/*", context.V(f.artefact))
	h.App.GET(NamespacesPath+"/*", context.V(f.namespace))
	h.App.GET(DirectPath+"/:alias", context.V(f.direct))
	h.App.GET(DirectPath+"/:alias/*", context.V(f.direct))
	h.App.GET(StoragesPath+"/*", context.V(f.storage))

	h.App.GET("/*", static.Static(path.Join(h.Config().GetWeb().StaticRootPath, "public"),
		static.Options{SkipLogging: true}))
}

type files struct {
	h         *api.Handler
	localLogs blobstore.Backend
}

func (f *files) manager() *orgmanager.Manager { return f.h.Manager() }

// segments returns the components of the path after the prefix.
func segments(c *context.Context) []string {
	// The router doesn't unescape the wildcard parameter.
	p := c.Param("*")
	if u, err := url.PathUnescape(p); err == nil {
		p = u
	}
	ans := []string{}
	for _, s := range strings.Split(p, "/") {
		switch s {
		case "":
		case ".", "..":
			// The relative components could escape the resource
			// authorized (e.g. /namespace/<public>/../../<private>).
			return nil
		default:
			ans = append(ans, s)
		}
	}
	return ans
}

// artefact serves /artefact/<org>/<project>/users/<user>/<task>/<file>.
func (f *files) artefact(c *context.Context) {
	seg := segments(c)
	if len(seg) < 5 {
		c.NotFound()
		return
	}
	if !c.IsLogged && !c.IsAgent() {
		c.NotFound()
		return
	}
	taskID := seg[4]
	task, err := f.h.DB().Driver.GetTask(f.h.Config(), taskID)
	if err != nil || task.ID == "" || task.ArtefactsDir() != path.Join(seg[:5]...) {
		c.NotFound()
		return
	}

	allowed := false
	switch {
	case c.IsAgent():
		allowed = c.AgentCanReadTaskArtefacts(&task)
	case c.User.IsAdmin() || task.IsOwner(c.User.ID):
		allowed = true
	default:
		cMode, _ := f.h.DB().Driver.GetSettingByKey(setting.SYSTEM_COMMUNITY_ENABLED)
		allowed = (cMode.Value == "true" && !c.Actor().IsScoped()) || c.HasProjectAccess(task.ProjectID, project.PermRead)
	}
	if !allowed {
		c.NotFound()
		return
	}
	static.ServeObject(c, f.h.Backend(), blobstore.AreaArtefacts, path.Join(seg...),
		static.ObjectOptions{AllowPresign: true, Fallback: f.localLogs,
			CacheControl: "private, no-cache",
			SymlinkURL:   f.symlinkURL(ArtefactsPath, path.Join(seg[:5]...))})
}

// symlinkURL returns the function that maps the target of a symlink to
// its URL when it stays inside the root of the resource.
func (f *files) symlinkURL(prefix, root string) func(key, target string) string {
	return func(key, target string) string {
		resolved, err := blobstore.ResolveSymlink(root, key, target)
		if err != nil {
			return ""
		}
		u := url.URL{Path: f.h.Config().GetWeb().BuildURI(prefix + "/" + resolved)}
		return u.EscapedPath()
	}
}

// namespacePath returns the number of components of the path of the
// namespace: <org>/<project>/ns/<name> or <org>/<project>/users/<user>/<name>.
func namespacePath(seg []string) int {
	switch {
	case len(seg) >= 4 && seg[2] == layout.NamespaceProjectDir:
		return 4
	case len(seg) >= 5 && seg[2] == layout.UsersDir:
		return 5
	}
	return 0
}

func (f *files) canReadNamespace(c *context.Context, n *namespace.Namespace) bool {
	if n.IsPublic() {
		return true
	}
	if c.IsAgent() {
		return c.AgentCanReadNamespace(n.ID)
	}
	return f.manager().NamespacePermission(c.Actor(), n) >= acl.PermRead
}

func (f *files) serveNamespace(c *context.Context, n *namespace.Namespace, file string) {
	if !f.canReadNamespace(c, n) {
		c.NotFound()
		return
	}
	opts := static.ObjectOptions{
		AllowPresign: true,
		CacheControl: n.CacheControl("/"+file, f.h.Config().GetStorage().NamespaceCacheTTL),
		SymlinkURL:   f.symlinkURL(NamespacesPath, n.Path),
	}
	if n.S3PublicDirect {
		// Downloads from the public dedicated bucket (no token).
		if r := blobstore.Router(); r != nil {
			opts.PublicURL = func(key string) string { return r.PublicURL(blobstore.AreaNamespaces, key) }
		}
	}
	static.ServeObject(c, f.h.Backend(), blobstore.AreaNamespaces, path.Join(n.Path, file), opts)
}

// namespace serves /namespace/<namespace path>/<file>.
func (f *files) namespace(c *context.Context) {
	seg := segments(c)
	n := namespacePath(seg)
	if n == 0 {
		c.NotFound()
		return
	}
	ns, err := f.manager().LookupNamespace(path.Join(seg[:n]...), orgmanager.RefContext{})
	if err != nil {
		c.NotFound()
		return
	}
	f.serveNamespace(c, ns, path.Join(seg[n:]...))
}

// direct serves /direct/<alias>/<file>: the namespace of the alias.
func (f *files) direct(c *context.Context) {
	ns, err := f.manager().ResolveAlias(c.Param("alias"))
	if err != nil {
		c.NotFound()
		return
	}
	seg := segments(c)
	if seg == nil && c.Param("*") != "" {
		c.NotFound()
		return
	}
	f.serveNamespace(c, ns, path.Join(seg...))
}

// storagePath returns the number of components of the path of the
// storage.
func storagePath(seg []string) int {
	switch {
	case len(seg) >= 3 && seg[0] == layout.UsersDir:
		return 3
	case len(seg) >= 4 && seg[0] == layout.StorageOrgRoot && seg[2] == layout.StorageOrgDir:
		return 4
	case len(seg) >= 6 && seg[0] == layout.StorageOrgRoot && seg[3] == layout.UsersDir:
		return 6
	case len(seg) >= 4 && seg[0] == layout.StorageOrgRoot:
		return 4
	}
	return 0
}

// storage serves /storage/<storage path>/<file> to the users that can
// read the storage (the agents download the storages with the task
// API).
func (f *files) storage(c *context.Context) {
	seg := segments(c)
	n := storagePath(seg)
	if n == 0 || !c.IsLogged {
		c.NotFound()
		return
	}
	st, err := f.manager().Storage(c.Actor(), path.Join(seg[:n]...), orgmanager.RefContext{}, acl.PermRead)
	if err != nil {
		c.NotFound()
		return
	}
	static.ServeObject(c, f.h.Backend(), blobstore.AreaStorages, path.Join(st.Path, path.Join(seg[n:]...)),
		static.ObjectOptions{AllowPresign: true, CacheControl: "private, no-cache",
			SymlinkURL: f.symlinkURL(StoragesPath, st.Path)})
}
