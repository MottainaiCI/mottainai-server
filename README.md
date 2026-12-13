# Mottainai Continuous Integration Server
[![LICENSE](https://img.shields.io/badge/license-GPL%20(%3E%3D3)-blue.svg)](https://spdx.org/licenses/GPL-3.0-or-later.html) [![master](https://img.shields.io/travis/MottainaiCI/mottainai-server/master.svg?label=master)](https://travis-ci.org/MottainaiCI/mottainai-server) [![develop](https://img.shields.io/travis/MottainaiCI/mottainai-server/master.svg?label=develop)](https://travis-ci.org/MottainaiCI/mottainai-server)

Build powerful, flexible and decentralized pipelines playable locally. Manage, Publish and release your task's produced content.

Mottainai is a Task Distributed, Continous Integration and Delivery system - it allows you to build, test, deploy and manage content built from custom tasks from different nodes in a network. You can hook specific tasks to Git repositories in a CI style, or either directly execute pipelines or production tasks in safe environments.

It uses polling and queues to handle tasks and pipelines through REST API. This permits to have agents under proxy or NAT without problems.

It was developed for building and releasing packages for Linux Distributions, it is used by [Sabayon Linux](https://www.sabayon.org/) to produce and orchestrate builds of community repositories and to build LiveCDs - but it's suitable for every workflow which is artefact-oriented. 

For more information, see the [documentation](https://mottainaici.github.io/docs/), also see the [Official Gentoo project](https://wiki.gentoo.org/wiki/Project:Build_Service) page.



## HTTP server

The server is built on [echo](https://echo.labstack.com/) v5 and exposes
only REST APIs plus the files of artefacts, namespaces, storages and
`public/`: the web interface is the dashboard that uses the APIs. Every
error is a JSON API response (`{"error", "status", "processed"}`).

### Vendored dependencies

The `vendor` directory is regenerated with `make vendor`: `go mod vendor`
plus the patches of `contrib/vendor-patches` (fixes of the vendored
modules not available upstream). Currently: `canonical/lxd`
`shared/cmd/table.go` ported to tablewriter v1 (the same patch of
lxd-compose: LXD pins tablewriter v0.0.5 while ssh-compose v0.13 and
lxd-compose v0.39 require v1.x). Never run `go mod vendor` alone.

### Code layout

| Package | Content |
|---|---|
| `pkg/server` | lifecycle of the server: setup of the services, registration of the API versions, background jobs, listener (HTTP/HTTPS) and graceful shutdown on `SIGTERM`/`SIGINT` (30 seconds to complete the requests in progress) |
| `pkg/api` | `api.Handler`: the services shared by the handlers (configuration, database, storage backend, task engine, authentication providers) |
| `pkg/api/schema`, `pkg/api/schema/v1` | route table of every API version (paths, methods, content types), shared by server, CLI, agent and scheduler |
| `pkg/api/v1` | `InitApiV1`: one package per module (`auth`, `users`, `tokens`, `organizations`, `agents`, `schedulers`, `nodes`, `queues`, `tasks`, `namespaces`, `storages`, `secret`, `webhook`, `settings`, `instances`, `stats`, `apidocs`), the file server (`files.go`) and the forge webhooks (`forgehooks`) |
| `pkg/orgmanager` | business logic of organizations, projects, namespaces, aliases, storages, ACL, agents and schedulers (the handlers only translate requests and errors) |
| `pkg/auth` | authentication providers (local, LDAP, GitHub, Gitea/Forgejo) |
| `pkg/layout` | tree of namespaces, storages and artefacts |
| `pkg/blobstore` | storage backends (`dir`, `s3`), checksums and incremental sync |
| `pkg/mottainai` | task engine: dispatching of tasks, pipelines and plans, healthcheck, statistics |
| `pkg/launcher` | launchers: inventory of the definitions of tasks/pipelines run by the authorized users with the identity of the owner |
| `pkg/instances` | history of the server instances (hostname, services, version, configuration) |
| `pkg/integration` | integrations of the organizations: `SCMProvider` interface, registry, connections, mapping of the repositories, owners and source credentials |
| `pkg/integration/githubapp` | SCM provider `github-app` (manifest, installations, check runs, installation tokens) |
| `pkg/integration/scmtoken` | `BaseProvider`: base struct embedded by the token based SCM providers (gitea, forgejo, gitlab) with the common functions (instance URL + access token, namespaces, webhooks created on the mapped repositories, events, commit statuses); the providers implement only the platform hooks (`Platform`) |
| `pkg/integration/gitea` | SCM providers `gitea` and `forgejo` |
| `pkg/integration/gitlab` | SCM provider `gitlab` |
| `pkg/integration/providers` | registry with all the SCM providers |

A module registers its routes with `Register(h *api.Handler)` and its
handlers are functions `func X(h *api.Handler) echo.HandlerFunc`:

```go
func Register(h *api.Handler) {
	g := h.Group()
	r := v1.Schema.GetNamespaceRoute
	r("show_all").ToEcho(g, ListNamespaces(h), common.SignIn)
}

func ListNamespaces(h *api.Handler) echo.HandlerFunc {
	return func(c *echo.Context) error {
		list, err := h.Manager().ListNamespaces(common.Actor(c), filter)
		return common.Reply(c, list, err)
	}
}
```

### API versioning

All the APIs are under `/api/<version>` (currently `/api/v1`, see
`pkg/api/schema/v1/api.go` for the complete route table). A new version
is a new route table (`pkg/api/schema/v2`) and a new package
(`pkg/api/v2`) registered by `pkg/server` beside the previous one: the
versions share the `api.Handler` and the business logic of
`pkg/orgmanager`, so the old version could stay available during the
migration of the clients. The paths are REST: `GET` reads, `POST`
creates or executes an action, `PUT` updates, `DELETE` removes. The path
parameters (`/tasks/:id/...`) are bound to the forms together with the
query string and the body.

Outside of the API (they are the URLs published behind a CDN):

| Path | Content |
|---|---|
| `/artefact/<org>/<project>/users/<user>/<task>/...` | artefacts and build log of a task |
| `/namespace/<namespace path>/...` | files of a namespace |
| `/direct/<alias>/...` | files of the namespace of a global alias |
| `/storage/<storage path>/...` | files of a storage (users with read permission) |
| `/api/v1/hooks/<webhook id>/<forge>` | webhooks of the forges |

### Sessions and CORS

The dashboard sessions are stateless cookies (`MottainaiSession`) signed
(HMAC-SHA256) and encrypted (AES-256) with `web.session_key`; the cookie is
`HttpOnly` and `SameSite=Lax` (`Secure` with https). All the instances must
share the same key; without it a random key is generated at start and the
sessions are lost on restart. `web.session_max_age` sets the validity
(default 14 days).

The dashboard can be served by another origin or site:

* `web.access_control_allow_origin`: origins of the dashboards (comma
  separated), CORS with credentials and preflight (`*` permits every
  origin but without credentials);
* `web.session_same_site`: `lax` (default) works when dashboard and server
  are on the same site, also on different subdomains (e.g.
  `dashboard.example.org` and `ci.example.org`); with another site (another
  registrable domain) use `none` (the cookie is `Secure`: https required).
  Some browsers block the third party cookies: with `none` the users
  must permit the cookies of the server;
* CSRF: a request that changes the state (POST/PUT/PATCH/DELETE) is
  authenticated by the session only if its `Origin` (or `Referer`) is the
  server, `web.application_url` or an origin of
  `web.access_control_allow_origin`. The requests with an API token, basic
  auth or agent token aren't affected. The captcha of the registration is
  generated by `/api/v1/auth/captcha` and served by
  `/api/v1/auth/captcha/:id`; the captchas are kept in memory by the
  instance that generated them (with more instances behind a balancer the
  registration needs sticky sessions).

### Commands and server instances

`mottainai-server daemon` starts the complete server: API, files,
branding images of the dashboard and, when `web.embed_webhookserver` is
enabled (default), the forge webhooks. `mottainai-server webhook` starts
an instance that serves only the forge webhooks, to split their
management from the API (set `web.embed_webhookserver: false` on the
daemons).

Every server process (daemon or webhook) is stored in the
`ServerInstances` collection. The id of the instance is a UUID generated
on the first start and stored in `web.instance_id_file` (default
`/var/lib/mottainai/mottainai-server.id`): the restarts update the same
document (`restarts` counts them, `first_started_time` is the first start
and `started_time` the last one). Every process on the same node needs
its own file (e.g. a different configuration for every systemd instance);
when the file can't be read or written the server starts with an id valid
only for that run (warning in the log). If the id is alive on another node
(the file was copied or is on a shared volume) the server logs a warning:
remove the file to generate a new id.

The document contains the hostname of the node, the services exposed,
version, PID, URL, listen address, the file of the id and the
configuration of the instance without credentials (passwords, secrets,
tokens, keys and the passwords of the URIs are `<redacted>`). The instance
updates `last_seen` every minute and it's marked `stopped` on graceful
shutdown; a `running` instance without heartbeat for 3 minutes (crash,
kill, node down) is reported as `unreachable`. The documents are kept
until a superadmin removes them (the stopped and unreachable instances).

| Method | Path | Description (superadmin) |
|---|---|---|
| GET | `/api/v1/instances` | instances, newest first, without configuration; filters `?hostname=&service=&status=` (`running`, `stopped`, `unreachable`) |
| GET | `/api/v1/instances/:id` | instance with its configuration |
| DELETE | `/api/v1/instances/:id` | removes an instance from the history (409 if alive) |

The `services` of an instance are the services registered at start:

| Service | Content | `daemon` | `webhook` |
|---|---|---|---|
| `api` | REST API `/api/v1` and the branding images of the dashboard (`/favicon`, `/images/logo`, `/images/logo_small`, from `web.application_branding_*`) | yes | no |
| `files` | files of artefacts, namespaces, storages | yes | no |
| `webhook` | forge webhooks `/api/v1/hooks/...` | with `web.embed_webhookserver` (default) | yes |

`?service=webhook` returns all the instances that receive the webhooks,
dedicated or embedded in a daemon.

## Services (systemd and OpenRC)

The services of server, agent and scheduler are available for systemd
(`*.service`, `contrib/systemd`, `mottainai-agent/contrib/systemd`,
`mottainai-scheduler/contrib/systemd`) and OpenRC (`*.initd` + `*.confd`
under `contrib/openrc` of the same directories):

```bash
$ make install-systemd   # SYSTEMDDIR=/usr/lib/systemd/system
$ make install-openrc    # INITDIR=/etc/init.d CONFDIR=/etc/conf.d CRONDIR=/etc/cron.d
```

| Service | Configuration | Environment (optional) |
|---|---|---|
| `mottainai-server` | `/etc/mottainai/mottainai-server.yaml` | `/etc/mottainai/mottainai-server.env` |
| `mottainai-agent` | `/etc/mottainai/mottainai-agent.yaml` | `/etc/mottainai/mottainai-agent.env` |
| `mottainai-scheduler` | `/etc/mottainai/mottainai-scheduler.yaml` | `/etc/mottainai/mottainai-scheduler.env` |

The environment file contains `KEY=VALUE` lines, e.g.
`MOTTAINAI_AGENT__TOKEN=mta_...` for the agent or, for the server,
`MOTTAINAI_SERVER_OPTS=--setup-admin-user` with the `MOTTAINAI_ADMIN_*`
variables of the superadmin bootstrap (remove them after the first start).
With OpenRC the options of the services are in `/etc/conf.d/<service>`.

More instances use a different configuration `/etc/mottainai/<name>.yaml`
(and `<name>.env`): with systemd the template units
(`mottainai-agent@<name>`, `mottainai-scheduler@<name>`), with OpenRC a
symlink of the service (`ln -s mottainai-agent /etc/init.d/mottainai-agent.<name>`).
The health check of the agent runs with the timer
`mottainai-agent-health.timer` (systemd) or with cron
(`/etc/cron.d/mottainai-agent-health`, OpenRC).

## Database and storage backends

| Section | Option | Values |
|---|---|---|
| `db.engine` | database driver | `mongodb` (default), `arangodb` |
| `storage.type` | artefacts/namespaces/storages backend | `dir` (default), `s3` |

With `mongodb` the connection is configured through `db.mongo_uri` (and
optionally `db.db_name`, `db.db_user`, `db.db_password`, `db.mongo_tls_ca`).
With `s3` the options live under `storage.s3` (`endpoint`, `bucket`,
`region`, `access_key`, `secret_key`, `use_ssl`, `path_style`,
`create_bucket`, `presigned_ttl_sec`). Build logs are always kept on
`storage.artefact_path`. See `contrib/config/mottainai-server.yaml.example`
and `contrib/docker-compose/docker-compose.mongodb-s3.yml`.

Data could be migrated between engines with `mottainai-exporter` and
`mottainai-importer`.

## Users and profiles

The users have three profiles:

* **superadmin**: global rights (all the organizations, nodes, queues,
  users and settings). The first superadmin is created only by the
  bootstrap (see below); then a superadmin can promote other users to
  superadmin (`mottainai-cli user set <id> -t admin`, `-t user` to remove
  it). The last superadmin can't be removed or deleted.
* **manager**: an user that is manager of at least one organization. The
  profile is automatic: every user that creates an organization becomes its
  manager, and a manager can promote other users to manager of the
  organization. It has no global rights: it administers only its
  organizations (projects, members, agent tokens, nodes and queues). A
  manager never becomes superadmin by itself.
* **user**: the registration always creates a simple user (also the first
  registration). Inside an organization an user sees only the projects (and
  the tasks) where it's associated.

Visibility of the users (`GET /api/v1/users`, `GET /api/v1/users/:id`,
`mottainai-cli user list|show`):

| Profile | Visible users |
|---|---|
| superadmin | all the users |
| manager | the members (managers included) of the organizations that he manages (only the organization of the scope with a scoped token); the superadmins only if they are members of those organizations; in community mode the directory of all the users |
| user | himself and the managers of his organizations; the list is denied |

The users that aren't visible aren't found (404).

The **name** of the users is unique in the platform (unique index of the
database, checked also on the registration, on the creation by the
external providers and on the rename). So the users are associated to
the resources by name or by id: roles of organizations and projects
(`PUT .../members` with `{"user": "bob"}` or `{"user_id": "<id or name>"}`),
ACL entries of namespaces, storages, secrets and launchers, owner of a
launcher and filter `user_id` of the audit trail. The members of an
organization see who are its managers (`GET /api/v1/orgs/:org/managers`,
`manager_users` in `GET /api/v1/orgs/:org`).

The lists of users and organizations are paginated on the database
(MongoDB skip/limit, ArangoDB `LIMIT` with full count):
`?page=` (from 1), `?page_size=` (default 50, max 500) and `?search=`
(case insensitive substring of the name, of the email for the
superadmins); the response is `{"items": [...], "total", "page",
"page_size"}`.

**Autocomplete** (selection of users and organizations in the forms and
in the shell completion): `GET /api/v1/suggest/users?q=<prefix>` and
`GET /api/v1/suggest/orgs?q=<prefix>[&all=true]` return the first entries
(`?limit=`, default 10, max 50) whose name starts with the text (case
insensitive; the superadmins match also the prefix of the email), sorted
by name and without the count of the matches (one query on the
database). The visibility is the one of the lists: `[{"id", "name",
"email"}]` (email only for the users whose details are visible) and
`[{"id", "name", "role"}]`. The shell completion of the CLI
(`source <(mottainai-cli completion bash)`) uses them for the arguments of
`org member` and `project member` (organization, project, user, role).

The TUI lists `:users` and `:orgs` are paginated too: `:users mario 2` is
the page 2 of the users that contain "mario".

**Community mode** (setting `system.community: true`): every user sees the
list of all the organizations (`GET /api/v1/orgs?all=true`) with only name
and description of the organizations where he isn't a member (no access to
projects, members or other information), and the managers see the
directory of all the registered users in `GET /api/v1/users` (only id and
name of the users outside their organizations) to select them and add
them to their organizations (`PUT /api/v1/orgs/:org/members`). The tokens
scoped on an organization/project never get the community access.

Every user (also without the superadmin profile) changes its own password
with the current one (`PUT /api/v1/auth/password` with
`current_password`, `password`, `password_confirm`; at least 8 chars).
Only the users with a local password (not the users created by LDAP or
OAuth) change it:

```bash
$ mottainai-cli user password    # prompts without echo (or reads stdin)
```

The superadmins change the password of the other users with `mottainai-cli
user edit`. With `system.signin_useronly_validation` (passwords validated
outside) the change is refused.

### Superadmin bootstrap

The superadmin is created at server start with `--setup-admin-user`
(`mottainai-server daemon`) when no superadmin exists. The bootstrap is
executed once: the instance that creates the superadmin takes an atomic lock
on the database, so when more instances (or clusters on the same database)
are started with the option only the first one creates it and the others
skip the bootstrap.

| Variable | Description |
|---|---|
| `MOTTAINAI_ADMIN_USER` | user name (mandatory) |
| `MOTTAINAI_ADMIN_EMAIL` | email (mandatory) |
| `MOTTAINAI_ADMIN_PASS` | plain password, or |
| `MOTTAINAI_ADMIN_PASS_FILE` | file with the password encrypted with lxd-compose |
| `MOTTAINAI_ADMIN_PASS_KEY` | base64 key of the encrypted file, or |
| `MOTTAINAI_ADMIN_PASS_KEY_FILE` | file with the base64 key |

The encrypted file uses the same algorithms of the storage encryption
(Argon2id + AES-256-GCM, lxd-compose format) with the DKA options of
`storage.encryption_dka` (the lxd-compose defaults if not configured):

```bash
$ lxd-compose security genkey                   # key -> security.key of the lxd-compose config
$ printf 'my-password' > admin.pass
$ lxd-compose security encrypt --secrets-file admin.pass --to admin.pass.enc
$ MOTTAINAI_ADMIN_USER=admin MOTTAINAI_ADMIN_EMAIL=admin@example.org \
  MOTTAINAI_ADMIN_PASS_FILE=admin.pass.enc MOTTAINAI_ADMIN_PASS_KEY_FILE=admin.key \
  mottainai-server daemon --setup-admin-user
```

### Authentication providers

The credentials are verified by the providers configured in the `auth`
section (see `contrib/config/mottainai-server.yaml.example`). Every
provider implements the interface `auth.Provider` (`pkg/auth`):

* `auth.PasswordProvider` (`Authenticate(ctx, username, password)`):
  * `local`: users and passwords of the database;
  * `ldap`: the user is searched with the service account (`bind_dn`,
    `base_dn`, `user_filter`) and the password is verified with a bind as
    the DN of the user (ldap://, ldaps:// or StartTLS);
* `auth.OAuthProvider` (`Begin`/`Complete`, Authorization Code flow with
  PKCE S256): `github` (also GitHub Enterprise), `gitea` and `forgejo`.

The provider returns an identity (provider, id, username, email) that
`auth.Registry` maps to a local user: the user with the identity linked
(`identities.<provider name>`), with `link_by_email` the user with the same
email, with `auto_create` a new user (without local password). Without
providers only `local` is enabled. A provider with `link_only` is used only
to link the accounts (e.g. the GitHub account that identifies the user of
the GitHub webhooks with `system.webhook.internal_only`): an identity is
linked to only one user.

| Method | Path | Description |
|---|---|---|
| GET | `/api/v1/auth/providers` | providers enabled and signup |
| POST | `/api/v1/auth/login` | `provider` (optional: password providers in order), `username`, `password`: starts the session |
| POST | `/api/v1/auth/logout` | ends the session |
| POST | `/api/v1/auth/register` | registration of a local user (captcha) |
| GET | `/api/v1/auth/user` | signed in user with its identities |
| GET | `/api/v1/auth/oauth/:provider[?link=true][&redirect=true]` | starts the OAuth login (or the link of the account to the signed in user): returns `{"url"}` or redirects |
| GET | `/api/v1/auth/oauth/:provider/callback` | callback of the provider: completes login/link and redirects to `/?oauth=ok\|error&provider=&action=login\|link`; with `&format=json` returns the user (dashboard that forwards code and state) |
| DELETE | `/api/v1/auth/oauth/:provider` | unlinks the identity |

The OAuth flow (state, PKCE verifier, expiry of 10 minutes, link or login)
is kept in the session: nothing is stored in the database and the access
token of the provider is discarded. The state is one-shot. The basic auth
of the API uses the password providers too.

### API tokens

The API tokens of the users (`Authorization: token <key>`) have a
validity:

```bash
$ mottainai-cli token create --name ci --expires 90d   # or 720h, a RFC3339 date, never
$ mottainai-cli token list                              # name, created, expires, last used, status
$ mottainai-cli token renew <token-id> --expires 30d   # also an expired token
```

Without `--expires` the server uses `web.token_default_ttl`;
`web.token_max_ttl` limits the validity (with it `never` is refused). An
expired token is refused with 401 (`Invalid or expired API token.`) until it's
renewed. The key is returned only on creation: the list shows only its last 4
chars. The last usage is updated at most every 5 minutes. The agent tokens of
the organizations have their own expiration (`--expires` on creation) and can
be renewed with `mottainai-cli org agent-token renew <org> <token-id> --expires
<duration|RFC3339|never>`. A scheduler or an agent with an expiring token
must be renewed before the expiration.

A token could be bound to an organization or to a project and could be
read only:

```bash
$ mottainai-cli token create --name sched --org acme --expires 365d            # organization token
$ mottainai-cli token create --name ci --org acme --project web --access read  # project token, read only
```

* **scope** (`--org`, `--project`): the token acts only on the
  resources of the organization (with `--project` only on the resources
  of the project: namespaces, storages, tasks, pipelines, plans, secrets
  bound to the project); the other organizations and projects aren't
  visible. A scoped token **never has the superadmin profile** (the
  superadmin APIs are refused) and it can't create organizations; a
  project token can't administer the organization (members, agents,
  schedulers, quotas). The user must be a member of the organization (and
  associated to the project). A token created with a scoped token
  inherits its scope.
* **access**: `read-write` (default) or `read`: a read-only token is
  refused (403) on every request that isn't `GET`, `HEAD` or `OPTIONS`.

## Organizations and projects

Every project belongs to an organization. Organization roles are `manager`
and `member`: the managers administer the organization and all its
projects, the members see only the projects where they are associated
(project roles `admin` and `member`). When an organization is created the
project `default` is created too (it's removed only with the
organization). The visibility of a project is `private` (associated users
and managers) or `public` (readable by every logged user). Namespaces,
secrets and webhooks can be linked to a project; namespaces and storages
belong to a project.

| Method | Path | Description |
|---|---|---|
| GET    | `/api/v1/orgs` | organizations of the user (paginated, `?all=true` directory in community mode) |
| GET    | `/api/v1/orgs/:org/managers` | managers of the organization (members) |
| GET    | `/api/v1/orgs/:org/audit` | audit trail of the organization (managers, see [Audit trail](#audit-trail)) |
| POST   | `/api/v1/orgs` | create (`{"name", "description"}`) |
| GET    | `/api/v1/orgs/:org` | show |
| DELETE | `/api/v1/orgs/:org` | delete (only with the default project) |
| PUT    | `/api/v1/orgs/:org/members` | set role (`{"user_id", "role": "manager"\|"member"}`, empty role removes) |
| GET    | `/api/v1/orgs/:org/projects` | projects visible to the user |
| POST   | `/api/v1/orgs/:org/projects` | create (`{"name", "description", "visibility"}`) |
| GET    | `/api/v1/orgs/:org/projects/:project` | show |
| PUT    | `/api/v1/orgs/:org/projects/:project` | update description/visibility |
| DELETE | `/api/v1/orgs/:org/projects/:project` | delete |
| PUT    | `/api/v1/orgs/:org/projects/:project/members` | set project role (`admin`, `member`, empty) |
| POST   | `/api/v1/orgs/:org/projects/:project/resources` | link secrets and webhooks: `{"kind", "id", "action": "link"\|"unlink"}` |

Namespaces and storages aren't linked: they are created inside the
project (see below).

Access to the projects:

* the **members** of the organization see and act only on the projects
  where they are associated (`member`: write, e.g. tasks, launchers, runs
  of the repositories; `admin`: also the administration of the project);
  the creator of a project becomes its admin;
* an user can be associated to a project **without being a member** of
  the organization (collaborator): he sees the organization (only name,
  description, managers and his projects, role `collaborator` in
  `GET /api/v1/orgs`) and sees and acts only on the projects where he's
  associated; he can't create projects;
* the managers see and administer all the projects;
* an user removed from the organization (`role: none`) leaves also all
  its projects.

### Tasks and pipelines of a project

Tasks, plans and pipelines have the `project_id` field: on creation it
accepts `<org>/<project>` or the project id and the user must be able to write
the project (member, project admin or org manager). The project is
**mandatory** (the creation without project fails with 400): the agents are
bound to an organization and run only the tasks of the projects of their
organization. The tasks of a pipeline inherit its project and the tasks
created by a plan the project of the plan (`--project` of `task create`,
`pipeline create` and `plan create`). The members of the project can manage (stop, clone,
delete) the tasks of the project and its readers can download the
artefacts. Tasks started by a webhook belong to the project that links the
webhook (the value written in the repository is ignored).

| Method | Path | Description |
|---|---|---|
| GET | `/api/v1/orgs/:org/projects/:project/tasks` | tasks of the project (newest first) |
| GET | `/api/v1/orgs/:org/projects/:project/pipelines` | pipelines of the project |

The references of the task to namespaces (`namespace`, `tag_namespace`)
and storages (`storage`) are resolved on creation in the project of the
task with the permissions of the user (the webhook owner for the tasks of
the webhooks) and stored as ids: `tag_namespace` requires the write
permission, `namespace` the read permission, the storages must be usable
by the project and by the owner of the task (see "Storages").

The daily statistics include `created_by_project`.

### CLI

Organizations and projects are managed with `mottainai-cli org` and
`mottainai-cli project` (every command accepts `--json`). Users are
referenced by id (`mottainai-cli user list` shows the ids); the role `none`
removes an user.

```bash
$ mottainai-cli org create acme --description "ACME corp"
$ mottainai-cli org member acme <user-id> manager
$ mottainai-cli org member acme <user-id> member
$ mottainai-cli org list
$ mottainai-cli project create acme web --visibility private
$ mottainai-cli project member acme web <user-id> member
$ mottainai-cli project link acme web secret <secret-id>   # or unlink
$ mottainai-cli project update acme web --visibility public
$ mottainai-cli project show acme web
$ mottainai-cli project tasks acme web
$ mottainai-cli project pipelines acme web
$ mottainai-cli task create --project acme/web --json task.json
$ mottainai-cli pipeline create --project acme/web --yaml pipeline.yaml
```

The lists of users and organizations are paginated (`--page`,
`--page-size`, `--search`; `user list --all` reads all the pages; `org list
--all` is the directory of all the organizations in community mode, with
your role). Other commands:

```bash
$ mottainai-cli org managers acme                    # visible to the members
$ mottainai-cli org audit acme --action launcher.run  # managers
$ mottainai-cli audit --task-id <task>                # your operations (superadmins: all)
$ mottainai-cli org nodes remotes acme --name builder1  # ssh remotes of the agents
$ mottainai-cli repository create acme web infra -f infra.yaml
$ mottainai-cli repository run acme web infra --workflow prod --action plan
$ mottainai-cli repository state acme web infra
$ mottainai-cli repository events acme web infra --workflow prod
$ mottainai-cli repository reports acme web infra
$ mottainai-cli repository report acme web infra <report-id>
$ mottainai-cli task create --type ssh --remote builder1 --json task.json
```

### Terminal output

The tables of `mottainai-cli` are rendered with
[lipgloss](https://github.com/charmbracelet/lipgloss) (rounded borders,
colored status values). The uploads and downloads (`namespace
upload/download`, `storage upload/download`, `task download`, also as tar
stream) show a progress bar for every active transfer
([bubbletea](https://github.com/charmbracelet/bubbletea)/bubbles) with
size, percentage and rate, a line for every completed file and the
totals. When the output isn't a terminal (pipes, CI) or with
`MOTTAINAI_CLI_NO_PROGRESS=1` only the lines of the completed files are
printed; the colors are removed when the output isn't a terminal.

### TUI (monitoring)

`mottainai-cli tui` (aliases `monitor`, `top`) is an interactive terminal
UI to monitor and manage the server, modelled on the Kubernetes tools
(kubectl/k9s):

| Concept | Kubernetes | Mottainai TUI |
|---|---|---|
| context | kubeconfig context | profile of the CLI (`-p`, `:ctx <name>`, `:ctx` lists them) |
| namespace | `-n`, `:ns` in k9s | organization: `--org`, `:org <name>`, `0` for all (`:org` lists them, enter on an organization scopes it) |
| resources | `:pods`, `:po` | `:tasks` (`t`), `:pipelines` (`pl`), `:launchers` (`ln`), `:nodes` (`no`), `:queues` (`q`), `:orgs` (`o`), `:projects` (`prj`), `:namespaces` (`ns`), `:storages` (`st`), `:schedulers` (`sch`), `:instances` (`inst`), `:users` (`u`), `:contexts` (`ctx`) |
| verbs | describe, logs, delete | `d`/`y` describe (YAML), `l` logs (follow) of a task, `ctrl+d` delete (confirmation), `s` stop, `r` start (tasks) or run (launchers), `c` clone, `x` reset of a queue |
| selectors | `--field-selector` | `:tasks running`, `:tasks failed`, `:instances unreachable` |
| pulse | `:pulse` | dashboard: overview (success rate, average duration, sparkline of the created tasks), tasks by status and result, completed tasks per day (30 days), agents online/offline, queues, server instances (superadmin) |

`/` filters the rows (regex), `<` `>` and `!` sort the columns, `esc` goes
back, `ctrl+r` refreshes (the views are refreshed every `--refresh`,
default 5s), `?` shows the help and `q` quits. `--readonly` disables the
actions that change the server.

```bash
$ mottainai-cli tui
$ mottainai-cli -p prod tui tasks running --org acme
$ mottainai-cli tui --readonly --refresh 10s
```

The history of the server instances is also available with
`mottainai-cli instance list|show|delete` (superadmin, `-o wide|json|yaml`).

## Launchers

The **launchers** are the inventory of the definitions of tasks and
pipelines of the projects of an organization. A launcher contains the
definition of a task or of a pipeline (`type: task|pipeline`) and it's
never started automatically (creation, server start): the authorized users
start it with **run** and the task/pipeline runs with the identity of the
user that defined it (the **owner**). So the users that run it get, for
that task, the permissions of the owner on the namespaces, storages and
secrets used by the task without having them.

* **key**: organization (`organization_id`) and `name`: any string, max 512
  characters (no control characters), escaped in the paths of the API. An
  unique index of the database guarantees the key.
* **definition**: `project` of the organization, `type` and the `task` or
  the `pipeline` (same format of the task/pipeline files), `description`.
  Who creates the launcher must be able to create tasks in the project and
  becomes the owner; the run is refused if the owner can't create tasks in
  the project anymore (the owner transfers the launcher to another member
  of the organization with `PUT` `{"owner": "<user>"}`). The tasks receive `MOTTAINAI_LAUNCHER`,
  `MOTTAINAI_LAUNCHER_RUN` and `MOTTAINAI_LAUNCHER_USER`.
* **access** (ACL like namespaces, storages and secrets): `visibility`
  `private` (only the entries) or `internal` (the members of the
  organization see it) and `entries` with subject `user`, `org` (the
  organization of the launcher) or `project` of the organization and
  permission `read` (show), `write` (run) or `admin` (change, remove). The
  owner, the managers of the organization and the admins of the project
  are admin. Organization members with `write` or `admin` permission can
  view the definition in the launcher detail and run the launcher. Viewing
  the ACL requires `admin`. A disabled launcher (`disabled: true`) can't run.
* **runs**: every run is recorded (user, time, task or pipeline created)
  and the launcher shows the last run.

| Method | Path | Description |
|---|---|---|
| GET | `/api/v1/orgs/:org/launchers` | launchers visible by the user (with the permission) |
| POST | `/api/v1/orgs/:org/launchers` | define a launcher |
| GET/PUT/DELETE | `/api/v1/orgs/:org/launchers/:name` | show, update (`owner` transfers it: only the owner), remove |
| POST | `/api/v1/orgs/:org/launchers/:name/run` | run: returns the run with the task/pipeline id |
| GET | `/api/v1/orgs/:org/launchers/:name/runs` | runs, newest first (`?limit=`) |

```bash
$ mottainai-cli launcher create acme "Deploy prod" --project web --task deploy.yaml \
    --visibility internal --grant project:web:write --grant user:carol:write
$ mottainai-cli launcher create acme "Nightly build" --project web --pipeline nightly.yaml
$ mottainai-cli launcher list acme
$ mottainai-cli launcher run acme "Deploy prod"
$ mottainai-cli launcher runs acme "Deploy prod"
$ mottainai-cli launcher update acme "Deploy prod" --owner carol
```

In the TUI `:launchers` (`:ln`) lists the launchers (type, project, owner,
permission, last run) and `r` runs the selected one (with confirmation).

## Audit trail

Every operation is recorded in the collection `AuditEvents`
(observability and auditing; the events are only appended):

* `api`: all the requests of the signed in users that change the state
  (methods other than GET/HEAD/OPTIONS; the logins, the logouts and the
  anonymous requests aren't recorded to avoid a huge flow of events): user, token,
  route, path, resource (kind and id/name), organization, HTTP status and
  client address;
* `task`: the operations of the tasks, e.g. the tag/append of a namespace
  with the artefacts of a task (`namespace.tag`, `namespace.append`) and the
  state of the infrastructure registered by the executors of the
  repositories (`repository.state`);
* `agent`: e.g. the remotes sent by the agents at the start
  (`agent.remotes`);
* explicit events: `launcher.run`, `launcher.owner` (transfer),
  `repository.run`, the operations on the namespaces.

Every event identifies the operation:

| Field | Content |
|---|---|
| `time`, `source`, `action` | UTC time, `api`/`task`/`agent`, name of the route of the API (`<group>.<name>` of the route table, e.g. `orgs.repository_create`, `users.edit`) or the explicit action |
| `user_id`, `user_name`, `token_id`, `from` | who executed it (and the client address) |
| `resource`, `resource_id` | kind and id/name of the target: on a creation the object created (e.g. `repositories`/`infra`), otherwise the parameter of the route (e.g. the launcher of `/launchers/:name`) |
| `organization`, `organization_id`, `project_id`, `details.project` | where |
| `method`, `path`, `route`, `status` | the request and its result |
| `details.req.*` | the data of the request (JSON or form, max 64 KiB, values truncated to 512 chars) |
| `details.resp.id`, `details.resp.error` | the id of the object created, the error of a failed operation |

The credentials are never stored: the fields whose name contains
password, token, privkey, private, credential, apikey, client/webhook
secret, encryption key, certificate (also in the nested objects), the
values `auth:<user>:<pass>` and PEM keys, the environment variables
with a sensitive name (`API_TOKEN=***`) and all the values of the
requests on the secrets (only name and description) are replaced by
`***`. The uploads (multipart, tar streams) aren't read.

**Retention**: with `audit.retention_enable: true` and
`audit.retention_days: N` in the configuration of the instance the events
older than N days are removed every `audit.cleanup_interval` (default
`1h`; one query on the database); `retention_days: 0` (default) keeps the
events forever. With more instances enable the cleanup only on one of
them (`retention_enable` is false by default): the secondary nodes don't
run the queries of the cleanup.

```yaml
audit:
  retention_enable: true
  retention_days: 180
  cleanup_interval: 1h
```

| Method | Path | Description |
|---|---|---|
| GET | `/api/v1/audit` | superadmins: all the events; the other users: their operations |
| GET | `/api/v1/orgs/:org/audit` | events of the organization (managers) |

Filters: `?user_id=&action=&source=&resource=&resource_id=&task_id=&search=`,
paginated (`page`, `page_size`), newest first.

```bash
$ mottainai-cli audit --action namespace.tag
$ mottainai-cli org audit acme --source task --page 2
```

## Repositories

A **repository** is a resource of a project: a git repository and a
branch with the properties that characterize the execution of its
workflows and services. The key is the project and the `name`.

* `url`, `branch` (default `main`), `secret` (name of the secret with the
  credentials of the clone: `auth:<user>:<token>` or a SSH private key),
  `integration` (informative: `<provider>/<id>` of the SCM integration),
  `properties` (inherited by all the workflows);
* `workflows`: executions of the native agent (`task`, `pipeline` with the
  definition) and of the integrated CI systems (`gitlab`, `argo`);
* `iac`: the **infrastructure as code** of the repository, executed with
  `opentofu`, `lxd-compose` or `ssh-compose`.

Every workflow has `tool`, `description`, `directory` (of the repository),
`service` (long running service), `image`, `queue`, `remote` (agent
remote of ssh-compose), `environment`, `secrets` and `properties` of the
tool. The actions of the tools (the first is the default):

| Tool | Kind | Actions | Properties |
|---|---|---|---|
| `task`, `pipeline` | workflow | `run` | |
| `gitlab` | workflow | `pipeline` | `url`, `project`, `ref`, `runner_token_env`, `api_token_env`, ... |
| `argo` | workflow | `submit`, `event` | `url`, `namespace`, `template`, `discriminator`, `token_env`, ... |
| `opentofu` | iac | `plan`, `apply`, `destroy`, `output` | `workspace`, `var_file`, `vars` |
| `lxd-compose` | iac | `apply`, `deploy`, `destroy`, `validate` | `project`, `environment`, `group`, `config` |
| `ssh-compose` | iac | `apply`, `validate` | `project`, `environment`, `group`, `remote` |

A **run** creates a task with the identity of the user (type = the
executor of the tool, e.g. `opentofu`) that checks out the repository at
the branch (or `commit`) with the properties of the repository and of the
workflow (`properties` of the task as `key=value`) and the variables
`MOTTAINAI_REPOSITORY`, `MOTTAINAI_WORKFLOW`, `MOTTAINAI_ACTION`,
`MOTTAINAI_BRANCH`. The native workflows create the task/pipeline of the
definition. The executors register on the repository:

* the **events** of the actions (`queued`, `started`, `progress`,
  `completed`, `failed`) with the external id (GitLab pipeline, Argo
  workflow) in the collection `RepositoryEvents`;
* the **reports** of the actions (e.g. the plan of opentofu, the output of
  lxd-compose) in the collection `RepositoryReports` (max 4 MiB);
* the **state** of every workflow: last action, status, commit and the
  characteristics of the infrastructure deployed/updated (outputs and
  resources of opentofu, summary of the changes). At the end of the task a
  state still `running` becomes `success` or `failed`.

Permissions (project roles): read (repositories, state, events, reports)
for the readers of the project, run for the writers, create/update/delete
for the admins of the project (and the managers of the organization). The
agents register events, reports and state only for the task that they are
running and only on the repository of the task.

| Method | Path | Description |
|---|---|---|
| GET/POST | `/api/v1/orgs/:org/projects/:project/repositories` | list (paginated, `?search=`), create |
| GET/PUT/DELETE | `/api/v1/orgs/:org/projects/:project/repositories/:name` | show, update, remove (with events and reports) |
| POST | `.../repositories/:name/run` | run `{"workflow", "action", "commit", "environment"}` |
| GET | `.../repositories/:name/state` | state of the workflows |
| GET | `.../repositories/:name/events` | events (`?workflow=&task_id=&type=`, paginated) |
| GET | `.../repositories/:name/reports[/:id]` | reports (the content only in the detail) |
| POST/POST/PUT | `/api/v1/repositories/:id/events\|reports\|state` | agents: events, reports and state of the task (`{"task", ...}`) |

```yaml
# infra.yaml (mottainai-cli repository create acme ops -f infra.yaml)
name: infra
url: https://git.example.org/acme/infra.git
branch: main
secret: infra-git-token
properties:
  region: eu-west
iac:
  network:
    tool: opentofu
    directory: tofu/network
    queue: iac
    properties:
      workspace: prod
    secrets:
      - name: cloud-credentials
        env: TF_VAR_api_token
  lab:
    tool: lxd-compose
    properties:
      project: lab
      environment: envs/lab.yml
workflows:
  build:
    tool: task
    task:
      image: debian:12
      script: [make]
```

```bash
$ mottainai-cli repository run acme ops infra --workflow network --action plan
$ mottainai-cli repository state acme ops infra
$ mottainai-cli repository events acme ops infra --workflow network
```

## Agents and organizations

The agents belong to an organization: they authenticate with an **agent
token** of the organization and they run only the tasks of its projects.
The queues are per organization too (the queue name is unique inside an
organization and the queue of a task is the one of the organization of its
project), so the scheduler assigns the tasks of a queue only to the nodes
of the same organization. There is no compatibility with the old
authentication (user API key `agent.api_key` + node `agent.agent_key`) and
with the queues without organization.

### Agent tokens

The managers of the organization (and the superadmins) manage the
tokens. The token (`mta_<id>_<secret>`) is printed only on creation:
the server stores only the hash of the secret.

```bash
$ mottainai-cli org agent-token create acme builders --expires 90d   # or 2027-01-01T00:00:00Z
$ mottainai-cli org agent-token list acme
$ mottainai-cli org agent-token revoke acme <token-id>   # the agents are rejected from the next request
$ mottainai-cli org agent-token delete acme <token-id>   # removes also its nodes
```

API: `GET/POST /api/v1/orgs/:org/agent-tokens`, `GET/DELETE
/api/v1/orgs/:org/agent-tokens/:id`, `POST /api/v1/orgs/:org/agent-tokens/:id/revoke`,
`PUT /api/v1/orgs/:org/agent-tokens/:id/expiration`,
`PUT/DELETE /api/v1/orgs/:org/agent-tokens/:id/queues`.

Agent configuration:

```yaml
agent:
  token: "mta_xxxxxxxx_xxxxxxxx"   # or env MOTTAINAI_AGENT__TOKEN
  # token_file: /etc/mottainai/agent-token
  # node_id_file: /srv/mottainai/.mottainai-agent-node-id
```

Every request of the agent uses the headers `Authorization: Agent <token>`
and `X-Mottainai-Node-Id: <node id>`. The agent token can't be used for the
user APIs and the user tokens can't be used for the agent APIs (register,
`GET /api/v1/nodes/self/tasks`).

### Node id

A node is identified by (agent token, node id). The node id must be stable
across restarts so the agent stores it in `agent.node_id_file` (default
`<parent directory of agent.build_path>/.mottainai-agent-node-id`, outside
the build path that is cleaned by the healthcheck); a random id is
generated on the first start. `agent.force_agent_id` still wins over the
file. The healthcheck (`mottainai-agent health`) reads the same file and
fails if the agent never started. Two agents on the same host need
different `node_id_file` (or `force_agent_id`) values.

### Queues override

The managers of the organization can override the queues and the
concurrency of the agents without touching their configuration. The
precedence is **node override > token override > agent configuration**
(the private queue `agent.private_queue` is part of the agent
configuration).

```bash
$ mottainai-cli org agent-token queues set acme <token-id> --queue docker_amd64=2 --queue lxd=1 --concurrency 3
$ mottainai-cli org agent-token queues clear acme <token-id>
$ mottainai-cli org nodes list acme
$ mottainai-cli org nodes queues set acme <node-id> --queue lxd=1 --concurrency 1
$ mottainai-cli org nodes queues clear acme <node-id>
$ mottainai-cli org nodes delete acme <node-id>
```

API: `GET /api/v1/orgs/:org/agents` (agents with the queues that they
support, effective queues and override), `GET/DELETE
/api/v1/orgs/:org/agents/:id`, `PUT/DELETE /api/v1/orgs/:org/agents/:id/queues`.
With `mottainai-cli node list|show|delete` (`/api/v1/nodes`) and the queue
APIs (`/api/v1/queues`, `/api/v1/nodequeues`) the managers see and manage
the nodes and the queues of their organizations, the superadmins all of
them.

The agents poll the server: the changes are applied on the next keepalive
(every 5–70 seconds, depending on the number of active nodes) without
restart. The keepalive response contains the effective queues, concurrency
and their source (`agent`, `token`, `node`): the agent logs when the
configuration is overridden and uses the effective concurrency as max
number of tasks executed at the same time. The node queue is aligned on
every keepalive: new queues are added and the removed queues are dropped
only when they have no tasks assigned.

#### Projects of an agent token

The queues belong to the organization (a task uses the queue with its
name in the organization of its project). The managers can restrict the
nodes of an agent token to the tasks of some projects of the organization
(default: all the projects):

```bash
$ mottainai-cli org agent-token projects set acme <token-id> web ci
$ mottainai-cli org agent-token projects clear acme <token-id>
```

API: `PUT /api/v1/orgs/:org/agent-tokens/:id/projects` (`{"projects":
["web", "ci"]}`, names or ids of the organization), `DELETE` to remove the
override. The token stores `projects_override` and its nodes the
effective `projects` (recalculated with the queues on the change of the
token and on every keepalive). The scheduler assigns a task only to the
nodes that allow its project (the tasks without a node stay waiting) and
the server rejects the assignment of a task of another project to a node
of the token (`/api/v1/nodequeues`) and the access of the agent to it.

A queue (`mottainai-cli queue delete`, `DELETE /api/v1/queues/:qid`) can be
removed only when no agent of the organization is associated to it (409
otherwise, with the list of nodes/tokens): it mustn't be in the effective
queues, in the agent configuration or in an override of a node or of a
token, and it must have no tasks/pipelines waiting or in progress.

### Schedulers

The `scheduler.api_key` of a scheduler is an **API token of the
organization created by a manager** (`mottainai-cli token create --org
<org> --name scheduler`): the heartbeat refuses the other tokens and the
organization of the scheduler is the organization of the token
(`scheduler.organization` is optional). The scheduler registers itself
and sends an heartbeat (`scheduler.heartbeat_sec`, default 30 seconds)
with the queues of its configuration, the queues monitored at the last
cycle and the number of agents; it monitors only the queues and the
agents of its organization. The response of the heartbeat contains the
queues to monitor and the default queue: the managers remap the queues at
runtime and the scheduler applies them at the next heartbeat, without
restart.

```bash
$ mottainai-cli org schedulers list acme          # id, host, alive, queues, override, monitored queues, agents
$ mottainai-cli org schedulers queues acme sched-01 --queue lxd --queue docker --exclude docker-slow
$ mottainai-cli org schedulers reset acme sched-01   # queues of the configuration
$ mottainai-cli org schedulers delete acme sched-01  # registration (it comes back with the next heartbeat)
```

| Method | Path | Description |
|---|---|---|
| PUT | `/api/v1/schedulers/:id` | heartbeat of the scheduler (`{"organization", "hostname", "config": {"queues", "excluded_queues"}, "monitored_queues", "agents"}`): returns the queues to monitor |
| GET | `/api/v1/schedulers` | schedulers of all the organizations (superadmin) |
| GET | `/api/v1/orgs/:org/schedulers` | schedulers of the organization (managers) |
| GET/DELETE | `/api/v1/orgs/:org/schedulers/:id` | show / remove the registration |
| PUT/DELETE | `/api/v1/orgs/:org/schedulers/:id/queues` | remap (`{"queues", "excluded_queues"}`, no queues means all the queues) / restore the configuration |

A scheduler is alive when its last heartbeat is newer than three
intervals.

Supported executors: `docker`, `lxd`, `incus` and `ssh` (plus the
executors of the repositories: `opentofu`, `lxd-compose`, `ssh-compose`,
`gitlab`, `argo`). Vagrant (libvirt/virtualbox) support has been removed.

### lxd and incus executors

The container executor uses the backends of
[lxd-compose](https://github.com/MottainaiCI/lxd-compose) (v0.39+) that
support both LXD and Incus: the task type `lxd` runs the task on LXD 6,
the task type `incus` runs the same executor on Incus (same options of
the agent: `lxd_endpoint`, `lxd_config_dir` with the `config.yml` of the
remotes of the client, `lxd_ephemeral_containers`, `lxd_cache_registry`,
`lxd_disable_local`, `lxd_excluded_remotes`). Enable them with
`agent.executor: [lxd, incus]` (both by default).

```yaml
type: incus
image: images:debian/12
script:
  - make test
```

### ssh executor

The `ssh` executor (task `type: ssh`, agent `executor: [ssh]`) runs the
task on a remote host over SSH through the
[ssh-compose](https://github.com/MottainaiCI/ssh-compose) library. The
remotes are defined in `<agent.ssh_config_dir>/config.yml` with the
ssh-compose format (password or public key auth, tunnel chain, optionally
encrypted with `agent.ssh_config_key`, env `MOTTAINAI_AGENT__SSH_CONFIG_KEY`):

```yaml
default-remote: builder1
remotes:
  builder1:
    host: 10.10.10.10
    port: 22
    auth_type: publickey
    privatekey_file: /etc/mottainai/ssh/id_ed25519
    user: mottainai
```

The task path on the remote is the option `mottainai_remote_tpath` of the
remote (e.g. remotes with different users or disks), otherwise
`agent.ssh_build_path` (default `/var/tmp/mottainai`). It's a different
directory from `agent.build_path`, the local directory of the agent where
the files of the task are prepared before the copy:

```yaml
remotes:
  builder2:
    host: 10.10.10.11
    user: ci
    options:
      mottainai_remote_tpath: /home/ci/mottainai
```

The task selects the remote with the field `remote` (default:
`agent.ssh_default_remote`, then the `default-remote` of the file):

```yaml
type: ssh
remote: builder1
queue: remote-builds
script:
  - make test
```

The agent copies with the push/pull API of the ssh-compose executor
(`RecursivePushFile`, `RecursivePullFile`, `RecursiveMkdir`) the source, the
artefacts, the decrypted storages and the secret files (mode 0600) under
`<task path>/<task id>` (mode 0700), runs the script from the task directory and pulls
the artefacts at the end (symlinks are skipped). The script and the
environment (env secrets included) are sent on the stdin of the remote
shell (`agent.ssh_shell`, default `/bin/sh`): they never appear on the
command line of the remote processes. The trees are walked by the agent
without following the symlinks (lstat): the links are pushed as links
and, on pull, recreated only when their target stays inside the
artefacts directory. On stop/timeout the process group
of the task is killed. The task directory is always removed at the end
(`agent.ssh_keep_workdir: true` keeps it for debug, the secret files are
removed anyway). Cisco device remotes aren't supported.

NOTE: ssh-compose v0.11 doesn't verify the host key of the remotes
(`InsecureIgnoreHostKey`): use the ssh executor only on trusted networks
until the host key verification is supported by the library.

### Repository executors (IaC)

The IaC workflows of the repositories run with the executors `opentofu`,
`lxd-compose` and `ssh-compose` (task types, enable them in the
`executor` list of the agent). The setup clones the repository at the
branch/commit of the run; every command of the tool then runs in a
container of the tool image (workflow `image`, docker settings of the
agent) with the checkout mounted like the docker executor, the working
directory = the workflow `directory`, the env/file secrets of the
workflow and the task environment. The `binds` of the task aren't used
and the tool CLI never runs on the agent host. The stdout of the JSON
commands (plan, state, outputs) is captured and never written in the
task output.

| Executor | Default image | Commands per action |
|---|---|---|
| `opentofu` | `ghcr.io/opentofu/opentofu:1.9` | `tofu init -input=false`, `tofu workspace select -or-create=true <workspace>`; `plan`: `tofu plan -input=false -out=.mottainai-tfplan` + `tofu show -json .mottainai-tfplan`; `apply`: `tofu apply -input=false -auto-approve`; `destroy`: `tofu destroy -input=false -auto-approve`; `output`: none. Then `tofu output -json` and `tofu show -json` |
| `lxd-compose` | `quay.io/mottainaici/lxd-compose:latest` | `apply`: `lxd-compose apply <project>`; `deploy`: `lxd-compose apply <project> --upgrade`; `destroy`: `lxd-compose destroy <project>`; `validate`: `lxd-compose validate`. Then `lxd-compose group list <project> --json` |
| `ssh-compose` | `quay.io/mottainaici/ssh-compose:latest` | `apply`: `ssh-compose apply <project>`; `validate`: `ssh-compose validate`. Then `ssh-compose group list <project> --json` |

Properties (`key=value` of the repository/workflow):

* `opentofu`: `workspace`, `var_file` (comma separated, relative to the
  module: `-var-file=`), `vars` (`k=v,k2=v2`: `-var k=v`). Credentials of
  the providers go in the secrets of the workflow (e.g. env `TF_VAR_*`,
  `AWS_*`), never in `vars`.
* `lxd-compose`/`ssh-compose`: `project` (required by apply, deploy,
  destroy), `group` (comma separated: `--enable-group`), `config` (default
  `.lxd-compose.yml`/`.ssh-compose.yml`: `-c`), `environment` (a
  directory replaces the `env_dirs` of the config through
  `LXD_COMPOSE_ENV_DIRS`/`SSH_COMPOSE_ENV_DIRS`, a file is passed to
  apply as `--vars-file`). All the paths are relative to the workflow
  directory and can't leave the repository.
* `lxd-compose`: `agent.lxd_config_dir` (LXD remotes and client
  certificates) is mounted read-only at the same path and passed as
  `--lxd-config-dir`; the `local` unix socket remote isn't available in
  the container.
* `ssh-compose`: `agent.ssh_config_dir` and the absolute `privatekey_file`
  of the remotes are mounted read-only at the same path (`SSHC_CONF`,
  `SSH_COMPOSE_GENERAL__REMOTES_CONFDIR`), the key of the encrypted file
  (`agent.ssh_config_key`) is only in the env of the container
  (`SSH_COMPOSE_SECURITY__KEY`). The remote of the task (`remote` of the
  task/workflow, property `remote`, `agent.ssh_default_remote`, then the
  `default-remote`) must exist and is passed to the templates as
  `--render-env remote=<name>` and env `MOTTAINAI_SSH_REMOTE`; the nodes
  still select the remote with their `endpoint`.

Registered on the repository (`task.repository_id`, failures of the
registration are written in the task output and never fail the task):
events `started`, `progress` (opentofu init), `completed`/`failed`; a
report (plan text or output of the command, masked and truncated to
4 MiB; `output`: JSON of the outputs) with the summary (`add`, `change`,
`destroy` from the JSON plan or the apply line; `groups`, `nodes` for the
compose tools); the state: status, commit (HEAD of the checkout),
outputs (sensitive values replaced by `(sensitive)`) and resources
(addresses of the state, or `<project>/<group>/<node>` of the compose
tools; empty after a destroy). The credentials mounted for the compose
tools are visible to the hooks of the projects that run in the
container: use dedicated queues/agents for the untrusted repositories.

### Remotes of the agents

The agents with the ssh executor send at the start (first registration
after the start of the process) the remotes of their ssh-compose
configuration (name, host, port, user, auth method, tunnel chain, default;
never the credentials): the collection `AgentRemotes` maps the endpoints
reachable by every agent and it's updated at every restart of the agent
(the remotes no more defined are removed, the removal of a node removes
its remotes). The members of the organization list them:

| Method | Path | Description |
|---|---|---|
| GET | `/api/v1/orgs/:org/remotes` | remotes of the agents of the organization (`?name=`) |
| GET | `/api/v1/orgs/:org/agents/:id/remotes` | remotes of an agent |

### Repository executors (CI integrations)

The workflows `gitlab` and `argo` of the repositories run tasks of type
`gitlab` and `argo` (agent `executor: [gitlab]`, `[argo]`). Both follow the
external execution, store its id as `external_id` of the events and of the
state of the repository workflow (pipeline id, workflow name) and store a
final json report and state. Exit status 0 only when the pipeline/workflow
succeeds; on stop/timeout of the task the pipeline is canceled / the
workflow terminated (`cancel_on_stop` / `terminate_on_stop`, default
`true`). The tokens come from the secrets of the workflow (env secrets)
and are never printed.

**gitlab** (action `pipeline`, needs the docker endpoint of the agent). The
gitlab-runner code isn't embedded: the agent runs the official
`gitlab-runner run-single` in a container (image `gitlab/gitlab-runner:latest`,
or `runner_image`/`image` of the workflow; its entrypoint must be
gitlab-runner). Properties:

| Property | Default | Description |
|---|---|---|
| `url` | | GitLab base URL |
| `project` | | project id or path (`group/project`) |
| `ref` | task branch | ref of the pipeline |
| `trigger` | `true` | create the pipeline through the API (`POST /api/v4/projects/:id/pipeline`) |
| `api_token_env` | `GITLAB_TOKEN` | env/secret with the API token (`PRIVATE-TOKEN`) |
| `runner` | `true` | start the runner container (`false`: shared/other runners) |
| `runner_url` | `url` | URL used by the runner |
| `runner_token_env` | `GITLAB_RUNNER_TOKEN` | env/secret with the runner authentication token (passed as `CI_SERVER_TOKEN`, never on the command line) |
| `runner_executor` | `shell` | `shell` or `docker` (`docker` binds the docker socket: only with `agent.docker_in_docker: true`) |
| `runner_docker_image` | `alpine:latest` | default image of the `docker` runner executor |
| `max_builds` | `0` | `--max-builds` (0: until the end of the pipeline) |
| `wait_timeout` | `0` | `--wait-timeout` (seconds) |
| `poll_interval` | `5s` | polling of pipeline and jobs |
| `insecure` | `false` | skip the TLS verification of the API |

The env variables `GITLAB_VAR_<NAME>` of the workflow (secrets included)
are passed as variables `<NAME>` of the pipeline, the `RUNNER_*` variables
to the runner container (options of run-single, e.g. `RUNNER_TAG_LIST`).
The runner logs go in the task output; the jobs changes become `progress`
events; the report contains the jobs (name, stage, status, duration) and
the state the counts per job status. The pipeline is created on the head
of `ref` (the GitLab API can't pin the task commit). With `trigger: false`
only the runner runs and the exit status is the runner one.

**argo** (actions `submit`, `event`, no containers; REST API of the Argo
Server, `Authorization: Bearer`). Properties: `url`, `namespace` (default
`argo`), `token_env` (default `ARGO_TOKEN`), `insecure`, `template`
(WorkflowTemplate for `submit`), `discriminator` (for `event`),
`label_selector`, `poll_interval` (default `5s`), `timeout` (max duration,
besides the task timeout), `terminate_on_stop`. The env variables
`ARGO_PARAM_<name>` become the parameters `<name>` of the workflow.

- `submit`: `POST /api/v1/workflows/{ns}/submit` of the WorkflowTemplate with
  labels `mottainai.io/task-id=<task id>,mottainai.io/repository=<repo id>`.
- `event`: the agent acts as webhook generator: `POST /api/v1/events/{ns}/{discriminator}`
  with payload `{task_id, repository_id, workflow, branch, commit, properties, parameters}`,
  then it waits for the workflow listing `mottainai.io/task-id=<task id>`
  (or the newest workflow matching `label_selector` created after the
  event). The WorkflowEventBinding must set the label from the payload:

```yaml
apiVersion: argoproj.io/v1alpha1
kind: WorkflowEventBinding
metadata: {name: mottainai-push}
spec:
  event:
    selector: discriminator == "push"
  submit:
    workflowTemplateRef: {name: build}
    metadata:
      labels:
        mottainai.io/task-id: payload.task_id
    arguments:
      parameters:
        - name: commit
          valueFrom: {event: payload.commit}
```

The workflow name is stored at once (event `started`, state `running`):
it's recorded even if the agent dies. The node phase changes go in the
task output and in `progress` events (data: phase, progress); the final
report has phase, start/finish times, nodes and outputs, the state the
output parameters of the workflow as `outputs`.

## Transfer as tar stream

Besides the transfer file by file, namespaces and artefacts of the tasks
are transferred as a single tar stream, optionally compressed
([tar-formers](https://github.com/geaaru/tar-formers) on agents and
CLI):

| Method | Path | Description |
|---|---|---|
| GET | `/api/v1/namespaces/:id/archive?compression=&filter=` | files of the namespace (`filter`: regex of the paths, repeatable) |
| POST | `/api/v1/namespaces/:id/archive/export` | files of the namespace selected and renamed by a specfile (body below) |
| POST | `/api/v1/namespaces/:id/archive?compression=&path=` | extracts the body in the namespace (in `path`); multipart with `spec` + `archive` to filter/rename |
| GET | `/api/v1/tasks/:id/artefacts/archive?compression=&filter=` | artefacts of the task |
| POST | `/api/v1/tasks/:id/artefacts/archive/export` | artefacts of the task with a specfile |
| POST | `/api/v1/tasks/:id/artefacts/archive?compression=` | upload of the artefacts by the agent of the task (also multipart with `spec`) |

`compression` (or the header `X-Mottainai-Compression`) is `none`, `gz`,
`zstd`, `xz` or `bz2`; `Content-Type: application/x-tar`. The response of
an upload is `{"files", "symlinks", "bytes", "filtered", "skipped"}`. The
symlinks are symlink entries. The entries that could escape the
destination are skipped on both sides: names with `..`, symlinks with
absolute targets or outside of the tree, hardlinks outside of the tree,
devices and fifos. The server builds and reads the streams over the
storage backend (`dir` and `s3`), so quotas and checksums apply as for
the other uploads.

### Specfile of tar-formers

The exports and the uploads accept a **specfile of tar-formers** (the same
YAML/JSON format of `tar-formers`) to filter and rename the entries. The
server applies it to the paths relative to the resource, with a leading
`/`:

```yaml
match_prefix: [/amd64/, /README]       # only these prefixes
ignore_files: [/amd64/debug.log]        # paths to skip
ignore_regexes: ['\.log$']              # regexes of the paths to skip
rename:                                 # single files
  - {source: /README, dest: /docs/README.md}
rename_paths:                           # prefixes
  - {source: /amd64/, dest: /x86_64/}
writer:                                 # exports only: what to send
  dirs: [amd64]                         # (default: the whole resource)
  files: [README]
```

The filters are applied before the renames. After the rename the entries
are checked like the others (a destination outside of the tree is refused
with 400; the targets of the symlinks are not changed and they must still
stay inside the resource). The options for the extraction on a filesystem
(`same_owner`, `remap_*`, `overwrite_perms`, ...) are ignored: the objects of
the store have no owner.

* **export** (`POST .../archive/export`): body JSON or YAML
  `{"compression": "zstd", "filters": ["regex"], "spec": {...}}`; the
  response is the tar stream;
* **upload** (`POST .../archive`): `multipart/form-data` with the part
  `spec` (the specfile, max 1 MiB) **before** the part `archive` (the tar
  stream, compressed as `?compression=`); the stream is never buffered.
  Without multipart the body is the plain tar stream.

The agent chooses the mode (`mottainai-agent.yaml`):

```yaml
agent:
  transfer_mode: tar          # files (default) or tar
  transfer_compression: zstd  # none, gz, zstd, xz, bz2
```

With `tar` the agent downloads the namespaces and the artefacts of the
root tasks and uploads the artefacts of the task as tar streams (with
`artefact_push_filters` the upload stays file by file). The encrypted
storages are always transferred file by file. The tasks with a specfile
(see below) always use the tar streams. CLI:

```bash
$ mottainai-cli namespace --org acme --project ci download stable ./out --tar --compression zstd
$ mottainai-cli namespace --org acme --project ci upload stable ./repo /repo --tar --compression gz
# --spec implies --tar: the server applies filters and renames
$ mottainai-cli namespace --org acme --project ci download stable ./out --spec export.yaml
$ mottainai-cli namespace --org acme --project ci upload stable ./build / --spec publish.yaml
```

### Tasks with tar-stream specfiles

The `Task` has two attributes with a specfile of tar-formers
(`specs.SpecFile` of tar-formers, used as it is):

| Attribute | Direction | Applied to | Alternative to |
|---|---|---|---|
| `tarstream_input_spec` | input | download of the namespaces and of the artefacts of the root tasks | `namespace_filters` |
| `tarstream_output_spec` | output | artefacts written by the upload of the task | `artefact_push_filters` |

A task can't define a specfile and the regex filters of the same
direction (400):

```yaml
name: build
image: alpine
namespace: repo
root_task: 6b17db982684e420d4212885
tarstream_input_spec:
  match_prefix: [/amd64/]
  rename_paths: [{source: /amd64/, dest: /packages/}]
tarstream_output_spec:
  ignore_regexes: ['\.log$', '^/tmp/']
  rename_paths: [{source: /dist/, dest: /}]
script:
  - make
```

With a specfile the agent uses the tar streams whatever its
`transfer_mode` (compression `transfer_compression`, default `zstd`): it
downloads with `POST .../archive/export` and uploads with the multipart
body; the server applies the specfile, so for the agent it's a task like
the others. The specfiles are part of the task definition (`mottainai-cli
task create --yaml task.yaml`, pipelines, webhooks): in the JSON/YAML of
the task they are objects, in the forms (`POST /api/v1/tasks`) and in the
database they are JSON text. The `secrets` of a task follow the same rule
(JSON text in the forms).

## Tree of the files

Namespaces, storages and artefacts follow a tree that reflects
organizations, projects and users (`pkg/layout`). With the `dir` backend
the tree is under `storage.namespace_path`, `storage.storage_path` and
`storage.artefact_path`; with the `s3` backend it's under the prefixes
`namespaces/`, `storages/` and `artefacts/` of the bucket.

```text
<namespace_path>/
  <org>/<project>/ns/<namespace>                 namespaces of the project
  <org>/<project>/users/<user>/<namespace>       namespaces of an user
<storage_path>/
  org/<org>/_org/<storage>                       storages of the organization
  org/<org>/<project>/<storage>                  storages of the project
  org/<org>/<project>/users/<user>/<storage>     storages of an user in a project
  users/<user>/<storage>                         personal storages
<artefact_path>/
  <org>/<project>/users/<user>/<task id>         artefacts and build log of a task
```

The names of organizations and projects never start with `_` and the
project storages can't be named `users`, so the paths never overlap. The
path of a resource is fixed at creation and stored in its document.

### Symbolic links

The symlinks of namespaces, storages and artefacts are stored as links
(real symlinks with the `dir` backend, so a tree can be sent as tar
stream as it is) and **never followed by the server**: when the trees
are read to be sent (tar streams, file server, lists, sync and tag,
checksums, quotas) the links are read with `lstat`/`readlink` and sent as
links, the server never reads the content (or the metadata) of their
target. Agents and CLI do the same on their side (uploads, push/pull of
the executors).

With the `dir` backend:

* the files are opened with `O_NOFOLLOW` after a `lstat` of every
  component: a path with a symlink in an intermediate component is
  refused (a link can't be used to read or write outside of the
  resource);
* `Get` of a link returns the link (`ErrSymlink`), never the target;
  `Stat` returns the target string and the checksum is the sha256 of the
  target string;
* `Put` replaces a link atomically instead of writing through it,
  `Delete` removes the link, `Copy` copies the link;
* the build log of a task (`build_<id>.log` in the artefacts) is opened
  with `O_NOFOLLOW` too: an artefact uploaded with that name as symlink
  can't redirect the reads or the appends of the log.

Rules of the links:

* the target must be **relative and stay inside the resource** (the
  namespace, the storage or the artefacts of the task): a link like
  `../../other-namespace/file` or `/etc/passwd` is refused on upload
  (`symlink` field of the upload APIs, 400), skipped in the tar streams
  and by the CLI uploads and by the agents with a warning;
* `s3` backend: an empty object with the target in the metadata
  `x-amz-meta-symlink` (the sha256 is the hash of the target);
* the file server answers `302` to the URL of the target (header
  `X-Mottainai-Symlink`): the permissions of the target are checked again;
* the lists with `?details=true` (`/namespaces/:id/files`,
  `/storages/:id/files`, the storage files of the task for the agents)
  return `{"path", "size", "symlink"}`: the clients recreate the links
  (only when they stay inside the destination directory) without
  downloading them;
* sync, tag, append and clone copy the link, not its target.

## Namespaces

A namespace always belongs to a project and has a scope:

* `user` (default): created by every user associated to the project for
  itself; the managers of the organization create the namespaces of the
  other users (`owner`);
* `project`: created by the managers of the organization and by the
  administrators of the project.

A namespace is identified by its id or by a reference; the relative
references are resolved in a project (`?org=&project=` of the API,
`--org/--project` of the CLI, the project of the task for the agents):

| Reference | Namespace |
|---|---|
| `<org>/<project>/<name>` | project namespace |
| `<org>/<project>/~<user>/<name>` | namespace of an user |
| `<org>/<project>/ns/<name>`, `<org>/<project>/users/<user>/<name>` | path |
| `<name>` | project namespace of the context |
| `~/<name>` | namespace of the user of the context (the owner for the tasks) |
| `~<user>/<name>` | namespace of an user in the project of the context |

Permissions (`read` to list and download, `write` to upload, remove,
tag/append/sync into it, `admin` to change options, ACL and aliases and to
delete it):

* superadmins, managers of the organization and the owner of an user
  namespace: `admin`;
* project namespaces: the administrators of the project `admin`, the
  members of the project `read`;
* `visibility: private` (default): the ACL entries grant the access to
  users and projects of the **same organization** (`user:<id or
  name>:<perm>`, `project:<id>:<perm>`): the owner or a manager associates
  the namespace to other users;
* `visibility: public`: `read` for everyone, anonymous users included
  (downloads without authentication, cacheable by the CDN).

| Method | Path | Description |
|---|---|---|
| GET | `/api/v1/namespaces?org=&project=&scope=&owner=` | namespaces visible to the user (`ref`, `permission`, `aliases`) |
| POST | `/api/v1/namespaces` | `{"organization", "project", "scope", "owner", "name", "description", "visibility", "cache", "acl"}` |
| GET | `/api/v1/namespaces/resolve?ref=<ref>[&org=&project=\|&task=]` | resolves a reference |
| GET/PUT/DELETE | `/api/v1/namespaces/:id` | show / update `{"description", "visibility", "cache", "acl"}` / delete with files and aliases |
| GET | `/api/v1/namespaces/:id/files` | files |
| POST | `/api/v1/namespaces/:id/files` | upload (multipart `file`, `path`, `name`) |
| DELETE | `/api/v1/namespaces/:id/files` | `{"paths": [...]}` |
| POST | `/api/v1/namespaces/:id/tag` | `{"task"}`: the namespace becomes equal to the artefacts of the task |
| POST | `/api/v1/namespaces/:id/append` | `{"task", "filters"}`: copies the artefacts of the task |
| POST | `/api/v1/namespaces/:id/sync` | `{"source", "delete", "dry_run", "filters"}` |
| POST | `/api/v1/namespaces/:id/clone` | `{"source"}`: sync with delete |

```bash
$ mottainai-cli namespace --org acme --project ci create repo --visibility public --ttl 3600 --cache-rule '\.json$=0'
$ mottainai-cli namespace --org acme --project ci create stable --scope project
$ mottainai-cli namespace --org acme --project ci list
$ mottainai-cli namespace --org acme --project ci upload ~/repo ./build /packages --replace -e '\.log$'
$ mottainai-cli namespace --org acme --project ci tag ~/repo <task-id>
$ mottainai-cli namespace --org acme --project ci sync stable ~bob/repo --delete --dry-run
$ mottainai-cli acl set namespace <namespace-id> --grant user:carol:write
```

### Tag, append and sync

Tag, append, sync and clone are incremental synchronizations
(`blobstore.Sync`): only the new and the changed files are copied (server
side copies, never downloaded and uploaded again) and, with tag/clone or
`delete`, the files not present in the source are removed. A file is
unchanged when it has the same size and:

1. the same sha256 in the metadata of the objects (S3, see below);
2. or the same ETag of the backend (S3 server side copies);
3. or the same modification time (the copies of the `dir` backend keep
   the modification time of the source);
4. or the same sha256 of the content (calculated reading both files).

So the tag of the artefacts of a task (manual or with `tag_namespace` at
the end of the task with success, `publish_mode: append` for append) keeps
the files unchanged with their ETag: the CDN caches stay valid. The tag of
a task requires the write permission of the owner of the task on the
namespace. The report (`copied`, `deleted`, `unchanged`, `skipped`) is
returned by the API; `dry_run` computes it without changes. The last
operation (type, source, user, time) is recorded in the namespace.

### Backends of the namespaces

A namespace stores its files on the default backend (`storage.type`) or
on an additional backend chosen at the creation, e.g. the critical
namespaces on the S3 cluster (redundancy and backup policies of the
object store) and the less critical ones on a local directory, exposed
also with rsync:

```yaml
storage:
  type: s3
  s3: { ... }
  namespace_backends:
    local:
      type: dir                      # dir or s3 (with s3: {...})
      path: /srv/mottainai/namespaces-local
```

```bash
# superadmin: backends of the platform and backends of an organization
$ mottainai-cli namespace backends
$ mottainai-cli org namespace-backends acme --set default --set local --default local
# users: backends of the organization (form of creation of the dashboard)
$ mottainai-cli org namespace-backends acme
$ mottainai-cli namespace --org acme --project ci create scratch --scope project --backend local
$ mottainai-cli namespace --org acme --project ci show scratch    # backend, local_path
```

* **Backends of an organization**: the superadmins enable the backends
  usable by an organization and its default backend (`PUT
  /api/v1/orgs/:org/namespace-backends {"backends": [...], "default"}`);
  without configuration an organization uses only the default backend. A
  namespace created without backend uses the default of its organization.
  `GET /api/v1/orgs/:org/namespace-backends` returns to the users of the
  organization the backends of the form of creation (name, type, default,
  presign, managed buckets, `s3_public_direct`, external buckets; the
  paths and the endpoints only to the superadmins);
  `GET /api/v1/namespace-backends` returns all the backends
  (superadmins).
* **Same backends on all the instances**: a namespace stores only the name
  of its backend. At the start every instance compares its storage
  (types, directories, endpoints, buckets, prefixes, external buckets;
  no credentials) with the configuration registered by the other running
  instances and logs the differences, also in `storage_warnings` of
  `GET /api/v1/instances/:id` (a different directory could be the same
  shared filesystem on another mount point, a different endpoint the same
  service on another network).

* The files of a `dir` backend are plain files in
  `<path>/<org>/<project>/ns/<name>` (user namespaces:
  `<path>/<org>/<project>/users/<user>/<name>`): the administrators of
  the namespace see the directory in `local_path` (e.g. for a module of
  rsyncd; exclude the temporary files `.mottainai-upload-*`). With more
  instances of the server the directory must be on a filesystem shared by
  all the instances (NFS, distributed filesystem).
* The artefacts and the storages use always the default backend. The
  copies between backends (tag/append of the artefacts, sync and clone
  between namespaces of different backends) stream the files through the
  server; on the same backend they are server side.
* The backend of a namespace is resolved from the path of the files and
  cached for one minute: a namespace created on an instance is seen by
  the other instances at most after the cache.
* The quotas of the providers of filesystem (zfs, btrfs, xfs) apply only
  to the directories of the default backend: use the `app` provider with
  additional backends.
* Two backends can't use the same directory.

**Read-only**: `PUT /api/v1/namespaces/:id {"read_only": true}`
(`namespace update --read-only`, administrators of the namespace)
refuses the changes of the files (uploads, removals, tag/append of the
tasks, sync/clone as destination) and the removal of the namespace; the
reads and the downloads continue. The block is immediate on all the
instances (the namespace is read at every request).

**Migration** to another backend (managers of the organization):

```bash
$ mottainai-cli namespace --org acme --project ci migrate scratch default --delete-source
$ mottainai-cli namespace --org acme --project ci show scratch    # migration: running/failed
$ mottainai-cli namespace --org acme --project ci migrate scratch --cancel [--force]
```

The namespace becomes read-only, the files are copied in background on
the new backend (a clean copy), then the backend of the namespace changes
and the namespace is writable again. With `delete_source` the files are
removed from the previous backend after two minutes (the other instances
stop reading them). A failed migration leaves the namespace read-only
with the error: start it again or cancel it (the partial copy is
removed); `--force` cancels also a migration still `running` interrupted
by a restart of the server.

| Method | Path | Description |
|---|---|---|
| GET | `/api/v1/namespace-backends` | backends of the namespaces (default first) |
| POST | `/api/v1/namespaces/:id/migrate` | `{"backend", "delete_source"}`: start the migration (202) |
| DELETE | `/api/v1/namespaces/:id/migrate` | cancel a failed migration (`?force=true` also a running one) |

### Files, ETag and CDN

The files are served at `<prefix>/namespace/<namespace path>/<file>` (and
`<prefix>/direct/<alias>/<file>`, see below) with the conditional requests
and the ranges:

* `ETag`: the sha256 of the metadata (S3), the ETag of the backend or,
  with the `dir` backend, an hash of size, name and modification time
  (with nanoseconds). `If-None-Match` returns `304 Not Modified`;
* `Cache-Control`: from the cache options of the namespace:

  ```json
  "cache": {
    "ttl": 3600,
    "immutable": false,
    "private": false,
    "rules": [{"pattern": "\\.json$", "ttl": 0}, {"pattern": "/index\\.html$", "ttl": 60}]
  }
  ```

  `ttl` (seconds) overrides `storage.namespace_cache_ttl` (default `0`),
  the first rule that matches the path of the file wins, `0` means
  `no-cache` (always revalidated with the ETag). The private namespaces
  (and `private: true`) use `Cache-Control: private` so the shared caches
  never store them; the public namespaces use `public`.

The private namespaces are readable by the users with the permission and
by the agents of the organization of the namespace.

### Global aliases

An alias exposes a namespace (for example of a project) at the global path
`<prefix>/direct/<alias>/...`, with the same permissions and cache options
of the namespace. The alias names (`[a-z0-9][a-z0-9_.-]*`, max 63 chars)
are unique in the installation: the name is the id of the document so the
database refuses the duplicates and the API returns `409 Conflict`. The
administrators of the namespace manage its aliases; the aliases are
removed with the namespace.

| Method | Path | Description |
|---|---|---|
| GET | `/api/v1/aliases` | aliases of the namespaces readable by the user |
| GET | `/api/v1/aliases/:alias` | show |
| PUT | `/api/v1/aliases/:alias` | `{"namespace": "<ref>"}` |
| DELETE | `/api/v1/aliases/:alias` | remove |

```bash
$ mottainai-cli namespace --org acme --project ci alias set stable-repo stable
$ curl -I https://ci.example.org/direct/stable-repo/packages/index.json
```

## Storages

A storage has a scope:

| Scope | Path | Created by |
|---|---|---|
| `org` | `org/<org>/_org/<name>` | managers of the organization |
| `project` | `org/<org>/<project>/<name>` | managers, administrators of the project |
| `user` | `org/<org>/<project>/users/<user>/<name>` | users associated to the project (managers for the other users) |
| `personal` | `users/<user>/<name>` | every user, for itself |

References: the id, the path, or relative to the project: `<name>`
(project), `~/<name>` and `~<user>/<name>` (user), `_org/<name>`
(organization), `~~/<name>` (personal).

A task uses a storage when:

* the project of the task is allowed: the project of the storage, the
  projects listed in `projects` (only projects of the same organization),
  every project of the organization for the organization storages without
  `projects`; or the owner of the task has access with the ACL;
* with `owner_tasks_only` (default for the user and personal storages)
  only the tasks of the owner use the storage;
* when the ACL contains `agent:<agent token id>` entries only the agents
  of those tokens download the storage.

The ACL entries grant the access to the users and the projects of the same
organization and to its agent tokens (`agent:<token id>:read`). The
superadmins, the owner and the managers of the organization administer the
storage; the members of the project read and write the project storages.

| Method | Path | Description |
|---|---|---|
| GET | `/api/v1/storages?org=&project=&scope=` | storages visible to the user |
| POST | `/api/v1/storages` | `{"organization", "project", "scope", "owner", "name", "projects", "acl", "owner_tasks_only"}` |
| GET | `/api/v1/storages/resolve?ref=<ref>[&org=&project=]` | resolves a reference |
| GET/PUT/DELETE | `/api/v1/storages/:id` | show / update `{"description", "projects", "acl", "owner_tasks_only"}` / delete with files |
| PUT | `/api/v1/storages/:id/projects` | `{"projects": [<name or id>]}` |
| POST | `/api/v1/storages/:id/clone` | copy in a new storage (e.g. another project of the organization) with the spec of the creation |
| GET/POST/DELETE | `/api/v1/storages/:id/files` | list / upload / remove `{"paths"}` |

```bash
$ mottainai-cli storage --org acme --project ci create cache --scope project --allow-project web
$ mottainai-cli storage --org acme --project ci clone cache web
$ mottainai-cli storage --org acme --project ci projects cache web docs
$ mottainai-cli acl set storage <storage-id> --grant agent:<agent-token-id>:read --grant user:carol:read
$ mottainai-cli storage --org acme --project ci upload ~/data ./dataset /
```

The agents download the storages of the task with the task API
(`/api/v1/tasks/:id/storages/:sid/files`), encrypted with the key of the
handshake (see "Storage encryption").

## Artefacts

The artefacts of a task are stored under
`<org>/<project>/users/<owner>/<task id>` (field `artefacts_key` of the
task, set on creation); the build log is
`<artefact_path>/<artefacts_key>/build_<task id>.log`. The agent uploads
them with `POST /api/v1/tasks/:id/artefacts`; `GET
/api/v1/tasks/:id/artefacts` lists them and the files are served at
`<prefix>/artefact/<artefacts_key>/<file>` (owner, superadmins, readers of
the project, agents of the organization).

## Access control (secrets)

The secrets keep their ACL document (`/api/v1/acl/secret/:id`): a secret
linked to a project gets an ACL bound to the organization of the project
with `read` for the project. The same API (`GET/PUT/DELETE
/api/v1/acl/:kind/:resource`, `kind` `namespace`, `storage` or `secret`)
shows and changes the ACL of namespaces and storages (stored inside their
documents; for namespaces `visibility` is `private` or `public`).
`GET /api/v1/orgs/:org/acl` returns the ACLs of the organization
(managers).

CLI: `mottainai-cli acl show|set|delete|list`, e.g.

    mottainai-cli acl set secret <secret-id> --org acme --grant project:<project-id>:read

## Quotas

With `storage.quota.enable` the directories of the organizations and of
the namespaces have a quota (bytes). The quotas are enforced by a
provider (`pkg/quota.Provider`: `Prepare`, `Apply`, `Used`, `Release`):

| Provider | Backend | How |
|---|---|---|
| `zfs` | `dir` | a dataset for every directory with quota (`zfs create -p`, `zfs set quota=`); the root dataset of every area (`quota.zfs_datasets`) must be mounted on the path of the area |
| `btrfs` | `dir` | a subvolume for every directory with quota (`btrfs subvolume create`, `btrfs qgroup limit`); quotas enabled on the filesystem (`btrfs quota enable`) |
| `xfs` | `dir` | project quotas (`xfs_quota -x -c 'project -s -p <dir> <id>'`, `limit -p bhard=`); filesystem mounted with `prjquota` |
| `app` | `dir`, `s3` | accounting of the application: the usage is the sum of the objects (recalculated every `rescan_sec`, updated on every write) and the writes over the limit are refused before writing |

The kernel providers refuse the writes with `EDQUOT`; every quota error is
returned as `507 Insufficient Storage`. `zfs` and `btrfs` create the
dataset/subvolume when the quota is set the first time: the directory
must not exist or must be empty (409 otherwise: move the data on the new
dataset). The datasets/subvolumes are destroyed with the namespace or the
organization. Nesting: with `xfs` a file belongs to one project (the data
of a namespace with quota isn't counted by the quota of its organization),
with `btrfs` the data of a nested subvolume isn't counted by the qgroup of
the parent; `zfs` and `app` count the nested quotas in the parents.

```yaml
storage:
  quota:
    enable: true
    provider: zfs             # zfs, btrfs, xfs, app (s3: always app)
    default_org: 200G         # quota of the new organizations (empty: none)
    default_namespace: 10G    # quota of the new namespaces (empty: none)
    org_areas: [namespaces, storages]
    rescan_sec: 600           # app provider
    zfs_datasets:
      namespaces: tank/mottainai/namespaces
      storages: tank/mottainai/storages
    # xfs_mountpoints: {namespaces: /srv}   # default: findmnt
```

| Method | Path | Who | Description |
|---|---|---|---|
| GET | `/api/v1/orgs/:org/quotas` | managers | quotas of the organization and of its namespaces with usage (`used_bytes`, `available_bytes`) |
| PUT/DELETE | `/api/v1/orgs/:org/quotas/:area` | superadmin | `{"limit": "200G"}` on `namespaces`, `storages` or `artefacts` |
| GET | `/api/v1/namespaces/:id/quota` | readers | quota and usage of the namespace |
| PUT/DELETE | `/api/v1/namespaces/:id/quota` | managers of the organization | `{"limit": "10G"}` (`0` keeps only the accounting) |

CLI: `mottainai-cli org quotas list|set|delete`, `mottainai-cli
namespace quota show|set|delete`.

### S3: native quotas of the object stores

The S3 backend uses the `app` provider: none of the object stores below
supports quotas on a prefix, so the quotas of organizations and
namespaces are enforced by the application. With
`storage.s3.bucket_per_org` every organization has its own bucket, so
the native quota of the bucket can be configured as a safety net on the
quota of the organization (not yet driven by Mottainai):

| Object store | Quota | API | Error over quota | Notes |
|---|---|---|---|---|
| Ceph RGW | per bucket and per user (max size, max objects) | `radosgw-admin quota set --quota-scope=bucket\|user`, Admin Ops `PUT /admin/user?quota`, `PUT /admin/bucket?quota`; usage `GET /admin/bucket?stats` | 403 `QuotaExceeded` | the stats are asynchronous and cached per gateway: the limit could be exceeded with more gateways |
| Silo (the Pigsty fork of MinIO, the reference S3 service of Mottainai) | hard quota per bucket (size only) | `mc quota set ALIAS/BUCKET --size`, MinIO compatible admin API `set-bucket-quota` (madmin-go is AGPL-3.0: a client would sign the call directly); usage `datausageinfo` | 400 `XMinioAdminBucketQuotaExceeded` | best-effort (based on the scanner); it replaces the MinIO community edition, no longer maintained |
| RustFS | hard quota per bucket (size only) | `rc bucket quota`, admin API `/rustfs/admin/v3/quota/{bucket}` (and the MinIO compatible `set-bucket-quota`) | `InvalidRequest` "Bucket quota exceeded" | young implementation with open issues on the accounting |

## S3 backend

With `storage.type: s3` every object uploaded by Mottainai has the sha256
of the content in the user metadata (`x-amz-meta-sha256`, like the S3 sync
of mark-devkit); the server side copies keep the metadata. The sync
operations compare the hashes without downloading the objects; the
objects uploaded by other tools get the metadata the first time that their
checksum is needed. The ETag served to the clients is the sha256, so it's
stable across copies, tags and syncs.

### Presigned URLs and STS

With `presigned_ttl_sec: 0` (default) the server proxies all the
downloads: the clients talk only with Mottainai and the S3 service could
stay on an internal network. With `presigned_ttl_sec > 0` (per backend:
`storage.s3` and every S3 backend of `storage.namespace_backends`) the
server checks the permissions and redirects (307) the client to a
presigned URL valid for the TTL, for that object, read only:

* `presign_endpoint` (`presign_use_ssl`): the host of the URLs when the
  clients reach the service with another host or domain (SigV4 signs the
  host): it must route to the same S3 service keeping the `Host` header
  (path style; with virtual host style on Ceph add the host to the
  zonegroup). The signature is local (no request to that host).
* `sts`: the URLs are signed with the temporary credentials of a role
  (`AssumeRole`, supported by Ceph RGW, RustFS and MinIO/Silo; RustFS
  requires a custom STS endpoint) instead of the credentials of the
  backend: the URL contains only the temporary access key and
  `X-Amz-Security-Token`. The credentials are cached and renewed before
  the expiration (`duration` > `presigned_ttl_sec`). When STS isn't
  available the download is proxied: the credentials of the backend are
  never used in their place.

### Dedicated buckets of the namespaces and s3_public_direct

A namespace on a S3 backend can store its files on a dedicated bucket
(`s3_bucket_mode`):

* `managed`: the bucket is created by Mottainai (name from
  `namespace_buckets.bucket_template` or `s3_bucket`; an existing bucket
  is refused) and removed with the namespace;
* `external`: an existing bucket (with an optional prefix and optional
  credentials) declared in `namespace_buckets.external` and selected by
  name (`s3_bucket`): Mottainai never creates, changes or removes it,
  it writes only the files of the namespace (removed with the namespace).

The files are stored at the root of the bucket (or of the prefix) with
the path relative to the namespace. A bucket (and an external bucket)
belongs to a namespace; the external buckets can't overlap.

`s3_public_direct` (public namespaces with a dedicated bucket, backends
with `namespace_buckets.public_direct`) redirects the downloads (307) to
the bucket readable without token: `<public_url>/<bucket>/<file>` for the
managed buckets, the `public_url` of the external bucket (or
`<public_url>/<bucket>/<prefix>/<file>`). On the managed buckets
Mottainai applies (and removes) the anonymous read policy (`s3:GetObject`,
no listing; RustFS refuses it with the Public Access Block); the external
buckets must be already public (`public: true`). With
`verify_public` (default) the bucket is checked with an anonymous request
on creation. The uploads and the API pass always from the server; the
Cache-Control of the namespace isn't applied to the redirected downloads.
A namespace with `s3_public_direct` can't become private: disable it
first (`PUT {"visibility": "private", "s3_public_direct": false}`).

```bash
$ mottainai-cli namespace --org acme --project ci create site --scope project --visibility public \
    --backend public --s3-bucket-mode managed --s3-public-direct
$ mottainai-cli namespace --org acme --project ci create www --scope project --visibility public \
    --backend public --s3-bucket-mode external --s3-bucket site --s3-public-direct
$ mottainai-cli namespace --org acme --project ci update site --s3-public-direct=false
```

The managed buckets and `s3_public_direct` are created by the managers of
the organization. The namespaces with a dedicated bucket aren't migrated
to other backends: create a new namespace and sync the files.

### A bucket per organization

With `storage.s3.bucket_per_org: true` the objects of every organization
are stored in a dedicated bucket `<bucket_prefix><org>` (default prefix
`mottainai-`), created on the first write:

| Area | Key | Bucket |
|---|---|---|
| namespaces | `<org>/<project>/...` | `mottainai-<org>` |
| artefacts | `<org>/<project>/users/<user>/<task>/...` | `mottainai-<org>` |
| storages | `org/<org>/...` | `mottainai-<org>` |
| storages | `users/<user>/...` (personal) | `storage.s3.bucket` |

Inside the bucket the keys are the same of the single bucket
(`[prefix/]<area>/<key>`), so an organization can be migrated with an
incremental `blobstore.Sync`. The name of the organization is converted
to a valid bucket name (lowercase, `[a-z0-9.-]`, max 63 characters):
when the name changes in the conversion a suffix with the sha256 of the
original name is appended, so two organizations never share a bucket.
The reads of an organization without bucket return an empty tree; the
copies between organizations (e.g. clone of a namespace) are server side
`CopyObject` between the buckets and keep the sha256 metadata. The
credentials need the permission to create the buckets (`s3:CreateBucket`).

The service used in `contrib/docker-compose/docker-compose.mongodb-s3.yml`
is [Silo](https://github.com/pgsty/silo), the maintained fork of MinIO.

### Other proposals

1. **Mapping of the areas to buckets** (`storage.s3.areas`): a bucket per
   area, e.g. the public namespaces on a bucket behind the CDN.
2. **Direct publishing of the public namespaces**: the public namespaces
   (or the aliases) are synchronized (with the same `blobstore.Sync`) on a
   bucket exposed directly by the CDN (`<bucket>/<alias>/...`), so the
   downloads don't pass through the server. The sync after every tag is
   incremental thanks to the sha256 metadata.
3. **Native quota of the organization buckets**: the quota of the
   organization applied also with the admin API of the object store
   (Silo `set-bucket-quota`, Ceph Admin Ops).
4. **Presigned URLs** (already available with
   `storage.s3.presigned_ttl_sec`): the server checks the permissions and
   redirects to the bucket.

## Daily task statistics

A server job (`stats` section: `enable`, `interval` default `15m`,
`history_days`, `lookback_days`) stores in the `TaskStatsDaily` collection
the statistics of every day for the whole platform, for every
organization and for every user (created/started/completed tasks,
results, average duration and wait time, tasks per queue/project/node).
The users never see the statistics of the whole platform:

| Method | Path | Who | Description |
|---|---|---|---|
| GET | `/api/v1/stats` | every user | status of the own tasks (by status, result, queue, project) |
| GET | `/api/v1/stats/daily?from=&to=` | every user | daily statistics of the own tasks |
| GET | `/api/v1/orgs/:org/stats` | managers of the organization | status of the tasks of the organization |
| GET | `/api/v1/orgs/:org/stats/daily?from=&to=` | managers of the organization | daily statistics of the organization |
| GET | `/api/v1/stats/platform?from=&to=` | superadmin | daily statistics of the platform |
| GET | `/api/v1/stats/platform/orgs?from=&to=` | superadmin | summary of every organization |
| POST | `/api/v1/stats/daily/refresh` | superadmin | forces the update |

The range is YYYY-MM-DD (default last 30 days, max 366 days). CLI:
`mottainai-cli stats daily --from 2026-11-01`.

## Pipelines with DAG

Besides `chain`, `group` and `chord` a pipeline could define a DAG with
the dependencies of every task (validated with
[heimdalr/dag](https://github.com/heimdalr/dag): unknown tasks and cycles
are refused on creation, `dag` can't be used with `chain`/`group`/`chord`):

```yaml
pipeline_name: release
project_id: acme/web
dag:
  build-amd64: []
  build-arm64: []
  test: [build-amd64, build-arm64]
  docs: []
  publish: [test, docs]
tasks:
  build-amd64: {...}
  build-arm64: {...}
  test: {...}
  docs: {...}
  publish: {...}
```

The server sends the roots (tasks without dependencies). At every cycle
the scheduler sends the tasks whose dependencies ended with success and
fails the waiting tasks that depend (directly or not) on a failed or
stopped task; the independent branches continue. The pipeline is
completed when all its tasks are ended. For the agents a task of a DAG is
a task like the others. The DAG is sent by the clients in the field `dag`
(JSON) of the pipeline creation.

## Swagger

With `swagger.enable: true` the OpenAPI 2.0 spec, generated from the routes
schema, is available at `<swagger.path>/doc.json` and the Swagger UI at
`<swagger.path>/index.html` (default `/api/v1/docs`). `swagger.visibility`
(`public`, `user`, `admin`) defines who can read them and
`swagger.include`/`swagger.exclude`/`swagger.hide_internal` which API groups
are exposed.

## Storage encryption

The storage files downloaded by the agents are encrypted end to end with a
throw-away session key negotiated at task bootstrap, like a TLS handshake.
No key material is stored, neither on the task nor on the server.

1. handshake (`POST /api/v1/tasks/:id/storage-key`, reserved to the agent
   assigned to the task and accepted only while the task is in
   setup/running state; it's mandatory, there is no plain download for the
   agents): the agent sends an ephemeral X25519
   public key and a random nonce; the server generates its own ephemeral
   X25519 pair and nonce and both derive the session key
   `HKDF-SHA256(ECDH shared secret, salt = client nonce | server nonce,
   info = "mottainai-storage-v1|" + task id)`. The server discards its
   private key and returns its public key, its nonce, the DKA options and
   a *ticket*. The session key never travels on the wire;
2. the server is stateless: the ticket is `{task id, node id, org id,
   session key, expiry}`
   sealed with the server master key `storage.encryption_key` using the
   lxd-compose helpers (Argon2id + AES-256-GCM). The agent keeps key and
   ticket only in memory and sends the ticket (header
   `X-Mottainai-Storage-Ticket`) on every
   `GET /api/v1/tasks/:id/storages/:sid/files/<file>` (and on
   `GET /api/v1/tasks/:id/storages/:sid/files`, the file list of the storage).
   The server opens it, checks task, expiry, that node and organization
   are the ones of the calling agent, task state and that the storage is
   used by the task and
   streams the file encrypted (missing ticket: 412, invalid/expired: 401);
3. the files stay encrypted on the agent disk (`<storagedir>.enc`) and are
   decrypted only in the inject phase: just before the docker container
   creation (bind mount), before the push on the LXD container (plain
   files removed from the host after the push).
   Key, ticket and encrypted files are wiped after the inject (or when the
   task is cleaned).

Stream format (`argon2id-aes256gcm-stream-v1`, see `pkg/storagecrypt`):

```
header  = "MSCS" | 0x01 | chunk size (uint32 BE, default 64KiB) | salt (16) | base nonce (12)
chunk_i = AES-256-GCM(Argon2id(session key, salt, DKA options), nonce_i, plain_i,
                      aad = header | i (uint64 BE) | final flag)
nonce_i = base nonce XOR i (last 8 bytes)
```

Salt and base nonce are random for every file. Only the last chunk carries
the final flag: truncation (e.g. a server read error, the stream isn't
completed), reordering, tampering and a wrong key/DKA options are detected
by the agent.

Server options:

```yaml
storage:
  # Master key that seals the tickets: base64, at least 32 bytes
  # (e.g. `lxd-compose security genkey`). When empty a random key is
  # generated at startup: valid only for the process lifetime and a
  # single server instance.
  encryption_key: ''
  # Ticket validity in seconds (0: web.task_deadline, 6h when also 0).
  encryption_ticket_ttl: 0
  encryption_dka:          # Argon2id options (lxd-compose defaults)
    time_iterations: 3
    memory_usage: 65536    # KiB
    key_length: 32         # AES-256
    parallelism: 4
```

The encryption is always enabled: an agent that can't complete the
handshake fails the task, it never downloads the storages in clear.

## Secrets in tasks

A task can request secrets (`pkg/secret`) that are delivered to the agent
at task bootstrap with the same session key of the storage handshake and
injected as environment variables or files:

```yaml
name: deploy
project_id: myorg/myproject
image: alpine
script:
  - ./deploy.sh
secrets:
  - name: registry-token        # secret name (or id)
    env: REGISTRY_TOKEN         # environment variable
  - name: deploy-key
    file: ssh/id_ed25519        # file relative to $MOTTAINAI_SECRETS_DIR
```

Exactly one of `env` (valid variable name) and `file` (relative path
without `..`) for each entry; duplicated variables/files are rejected on
creation (400). On form requests the field is also accepted as
`<name>:env:<VAR>` / `<name>:file:<path>`.

**Authorization.** A secret is delivered only when it has an ACL bound to
the organization of the task project that grants at least read to the
task: an entry `project:<project id>` (>= read), an entry `org:<org id>`
(>= read) or visibility `internal`/`public`. A secret **without ACL is
never delivered** (and the task fails). Bind it with:

```bash
# explicit ACL
mottainai-cli acl set secret <secret id> --org <org name> --grant project:<project id>:read
# or link the secret to the project: the ACL with project read is created
mottainai-cli project link <org> <project> secret <secret id>
```

The `privkey` field is the name/id of the secret with the credentials of
the source clone (`auth:<user>:<pass>` or a SSH private key): it's
delivered with the same mechanism and rule. Credentials in clear in the
field are refused on task creation. The agents have no access to the `/api/v1/secrets` routes.

**Delivery flow.**

1. the agent runs the handshake (once per task, shared with the storages);
2. `POST /api/v1/tasks/:id/secrets` with the ticket (header
   `X-Mottainai-Storage-Ticket`), reserved to the agent of the task and
   only in setup/running state. The server verifies the ticket (task,
   node, organization, expiry), resolves the secrets with the rule above
   and returns the JSON list `[{name, env|file, value}]` sealed with
   AES-256-GCM under `HKDF-SHA256(session key, random salt,
   info = "mottainai-secrets-v1|" + task id)` (scheme
   `hkdf-sha256-aes256gcm-v1`). The values are never logged;
3. the agent opens the payload in memory. Env secrets are added to the
   task environment; files are written (0600, directory 0700) in a private
   directory on tmpfs (`$XDG_RUNTIME_DIR`, `/run/user/<uid>`, `/dev/shm` or
   `/run`, the first tmpfs available; without tmpfs the task fails: the
   values are never written on the agent disk);
4. at the end of the task the files are overwritten and removed, values,
   session key and ticket are wiped.

Per executor:

| Executor | env | files |
|---|---|---|
| docker | container env (removed from the config of the committed cache image) | tmpfs dir bind mounted read-only on `/run/mottainai-secrets` |
| lxd | env of the exec only (not in the container config) | pushed in `/run/mottainai-secrets` and removed when the execution ends (before the cache image commit) |

`MOTTAINAI_SECRETS_DIR` points to the files directory in the container.

**Masking.** Every delivered value (>= 4 chars, plus the single lines >= 8
chars of multi-line values) is replaced with `***` in the output sent by
the agent (and in the agent log). The output is masked chunk by chunk: a
value split across two writes of the process could be not masked.

## Webhooks

Webhooks start tasks and pipelines from the events of GitHub, GitLab, Gitea
and Forgejo. Create a webhook with `mottainai-cli webhook create
github|gitlab|gitea|forgejo` and configure it on the forge with:

* URL: `<server>/api/v1/hooks/<webhook url id>/<type>`, where type is
  `github`, `gitlab`, `gitea` or `forgejo`.
* Secret: the webhook `key`. GitHub (`X-Hub-Signature-256`), Gitea
  (`X-Gitea-Signature`) and Forgejo (`X-Forgejo-Signature`) sign the body
  with HMAC-SHA256; GitLab sends it as `X-Gitlab-Token`.
* Content type: `application/json`.

Processed events:

| Forge | Events |
|---|---|
| GitHub | `push`, `pull_request` |
| GitLab | `Push Hook`, `Tag Push Hook`, `Merge Request Hook`, `Issue Hook` |
| Gitea/Forgejo | `push` (branches), `create` (tags), `pull_request` |

Pull/merge requests are processed only if the system setting for PRs is
enabled. Closed PRs and deleted branches/tags are ignored.

The task/pipeline is read from the webhook or from `.mottainai.{json,yaml}`
/ `.mottainai-pipeline.{json,yaml}` of the repository. The event data is
available as environment variables: `GITHUB_EVENT_*`, `GITLAB_EVENT_*`,
`GITEA_EVENT_*`, `FORGEJO_EVENT_*` (for example `*_EVENT_TYPE`,
`*_EVENT_REPO_NAME`, `*_EVENT_REF`, `*_EVENT_COMMIT`, `*_EVENT_PR_NUMBER`).

The commit status (pending, running, success, failure, error) with the link
to the task/pipeline is reported when the forge API token is configured
(`web` section, or `MOTTAINAI_WEB__<KEY>` environment variables):

| Key | Description |
|---|---|
| `github_token_user` | GitHub API token |
| `gitlab_url`, `gitlab_token` | GitLab instance (default `https://gitlab.com`) and token (`api` scope) |
| `gitea_url`, `gitea_token` | Gitea instance and token (repository write) |
| `forgejo_url`, `forgejo_token` | Forgejo instance and token (repository write) |
| `webhook_status_context` | name/context of the commit status (default `mottainai`) |

### Integrations (SCM providers)

The integrations connect an organization to a source code platform. They
are distinct from the OAuth providers of `auth.providers`:

| | OAuth provider (`auth.providers`) | Integration (organization) |
|---|---|---|
| purpose | login and link of the identity to the user | CI integration: events, clone, results |
| configuration | server configuration | per organization, by its managers (API/dashboard); more integrations per organization (e.g. github.com and GitHub Enterprise) |
| URLs | `.../auth/oauth/<provider>/callback` | own webhook and callback URLs for every integration |
| credentials | client id/secret in the configuration | encrypted at rest with `storage.encryption_key` (required) |

Every integration is implemented by a provider of the interface
`integration.SCMProvider` (`pkg/integration`); a new platform is a new
provider registered in `pkg/integration/providers`. The API, the events,
the owners of the tasks and the clone credentials are the same for every
provider:

* **integration**: created by a manager with the specification of the
  provider; the creation could require a browser step (`browser`: `GET`
  URL or `POST` form for the platform).
* **connections** (e.g. the installations of a GitHub App): linked by a
  manager with the browser flow of `connect`; the platform redirects to
  `/api/v1/integrations/:provider/:id/callback/:step`, the provider checks
  the signed state (integration, organization, manager; 30 minutes) and
  stores the manager that manages the connection (`linked_by`,
  `external_login`, `verified`). The callbacks redirect to the dashboard
  with `/?integration=<provider>&id=<id>&step=<step>&result=ok&action=<action>`
  or `result=error&reason=...` (`?format=json` for JSON).
* **repositories**: only the repositories mapped explicitly to a project of
  the organization create tasks (optional regex `filter` of the refs).
* **events** (`POST /api/v1/integrations/:provider/:id/webhook`, verified by
  the provider): the events of a mapped repository create the
  task/pipeline of the repository (`.mottainai.{json,yaml}`) in the mapped
  project. The owner is the author when his identity (identity provider of
  the integration) is linked and he's a member of the project (or manager
  of the organization), otherwise the manager of the connection; with
  `system.webhook.internal_only` the events of the other authors are
  rejected. The server clones with the credentials of the provider; the
  tasks have `privkey: integration:<provider>:<reference>` and the agent
  receives, with the secrets of the task, credentials generated at the
  start of the task (never stored). The results are reported by the
  provider (`webhook_status_context`).

| Method | Path | Description (managers) |
|---|---|---|
| GET | `/api/v1/integrations/providers` | SCM providers of the server |
| GET | `/api/v1/orgs/:org/integrations` | integrations of all the providers |
| POST | `/api/v1/orgs/:org/integrations/:provider` | create (specification of the provider) |
| GET/PUT/DELETE | `/api/v1/orgs/:org/integrations/:provider/:id` | show (with the `urls` to configure on the platform), update, remove |
| GET | `/api/v1/orgs/:org/integrations/:provider/:id/connect` | browser step to link a connection (`?redirect=true`) |
| GET | `/api/v1/orgs/:org/integrations/:provider/:id/connections` | linked connections |
| GET/PUT | `/api/v1/orgs/:org/integrations/:provider/:id/connections/:conn/repositories` | repositories and mapping (`{"repositories": [{"repo": "owner/name", "project": "web", "filter": "..."}]}`) |
| DELETE | `/api/v1/orgs/:org/integrations/:provider/:id/connections/:conn` | unlink a connection |

#### Provider `github-app`

Mottainai acts as a GitHub App of the organization; the connections are
the installations of the app and the results are reported as **Check
Runs**. The `identity_provider` of the app (default `github` for
github.com) is the OAuth provider of the identities of the authors.

Specification of `POST /api/v1/orgs/:org/integrations/github-app`:

* `mode: manifest` (default): `name`, optional `github_org` (owner of the
  app, default the user account), `public`, `web_url`, `api_url`,
  `identity_provider`. The response has a `POST` browser step with the
  `manifest`: GitHub creates the app with the URLs of the server and
  redirects to the callback `manifest`, that stores the credentials.
* `mode: import`: an app created on GitHub with `app_id`, `slug`,
  `private_key`, `webhook_secret`, `client_id`, `client_secret` (plus the
  endpoint fields). Configure on the app the `urls` of the response
  (webhook; setup and callback URL with *Request user authorization (OAuth)
  during installation* enabled), the permissions contents (read),
  metadata (read), checks (write), statuses (write), pull requests (read)
  and the events push and pull request.

`PUT` changes `name`, `identity_provider`, `client_id` or rotates
`private_key`, `client_secret`, `webhook_secret`. For GitHub Enterprise set
`web_url` (the API is `<web_url>/api/v3/` or `api_url`) and the
`identity_provider` of the same instance.

`connect` returns the URL of the installation; after the installation
GitHub redirects to the callback `setup`: with the OAuth code the server
checks that the GitHub user can access the installation. The
installations created directly on GitHub aren't linked; the repositories
removed from an installation lose their mapping and uninstalling the app
removes the connection. The server clones with an installation token, the
agents with a token valid only for the repository with read permission
(`privkey: integration:github-app:<app>:<installation>:<owner/repo>`).

```bash
$ mottainai-cli org integrations providers
$ mottainai-cli org integrations create acme github-app --set name=acme-ci --set github_org=acme-gh
$ mottainai-cli org integrations create acme github-app --set mode=import --set app_id=123 \
    --set slug=acme-ci --set client_id=Iv1.abc --set-file client_secret=client.secret \
    --set-file private_key=app.pem --set-file webhook_secret=webhook.secret
$ mottainai-cli org integrations connect acme github-app <id>
$ mottainai-cli org integrations connections acme github-app <id>
$ mottainai-cli org integrations repos acme github-app <id> <installation>
$ mottainai-cli org integrations map acme github-app <id> <installation> acme-gh/site=web \
    --filter 'acme-gh/site=refs/heads/main'
```

With the manifest mode the CLI writes an HTML page that submits the form
to GitHub (open it in the browser).

#### Providers `gitea`, `forgejo` and `gitlab`

Gitea, Forgejo and GitLab don't have apps like GitHub: the integration is
an instance (base URL) with an **access token** of a user (better a bot
account) created by a manager; there isn't a browser flow (`connect`
returns the page of the platform where the tokens are managed and the
`callback` isn't used). The tokens are encrypted at rest with
`storage.encryption_key` (mandatory) and the webhook secret is generated by
Mottainai.

* **connections**: the namespaces accessible by the token, listed from the
  API: the user of the token and its organizations for Gitea/Forgejo (the
  id of the connection is the name), the namespaces (`/api/v4/namespaces`)
  for GitLab (the id is the numeric id of the namespace, e.g. `42`, since
  the path of the subgroups contains slashes). To connect a new namespace
  give the user of the token access to it.
* **mapping**: mapping a repository creates its webhook through the API
  (URL `/api/v1/integrations/<provider>/<id>/webhook` and the secret of the
  integration); removing the mapping, the connection or the integration
  removes it. Events of the repositories are matched by their id on the
  platform (a renamed repository keeps its mapping).
* **events**: Gitea/Forgejo `push` (branches), `create` (tags),
  `pull_request` verified with the HMAC-SHA256 of `X-Gitea-Signature` or
  `X-Forgejo-Signature`; GitLab push, tag push and merge request events
  verified with `X-Gitlab-Token`. They run the pipelines/tasks of the
  repository in the mapped project like the other webhooks.
* **results**: commit statuses (`/api/v1/repos/{owner}/{repo}/statuses/{sha}`,
  `/api/v4/projects/:id/statuses/:sha`) set with the token.
* **clone**: the server and the agents clone with the token as password
  (`privkey: integration:<provider>:<integration>:<owner/repo>`, username
  the user of the token for Gitea/Forgejo, `oauth2` for GitLab), or with the
  optional read only `clone_token` (and `clone_username`).

Specification of `POST /api/v1/orgs/:org/integrations/{gitea,forgejo,gitlab}`:
`url` (mandatory for Gitea/Forgejo, default `https://gitlab.com`), `token`
(verified with `GET /user`), optional `name`, `identity_provider` (OAuth
provider of the same instance used to resolve the authors), `clone_token`,
`clone_username`. `PUT` changes `name`, `identity_provider`,
`clone_username` or rotates `token` and `clone_token`.

Scopes of the token: Gitea/Forgejo `read:user`, `read:organization`,
`write:repository` (the user must be admin of the repositories to manage
their webhooks); GitLab `api` (a personal access token or a group access
token with role Maintainer). Gitea/Forgejo block the webhooks to private
addresses unless the host of Mottainai is in `[webhook] ALLOWED_HOST_LIST`.

```bash
$ mottainai-cli org integrations create acme forgejo --set url=https://codeberg.org \
    --set-file token=forgejo.token
$ mottainai-cli org integrations connections acme forgejo <id>
$ mottainai-cli org integrations repos acme forgejo <id> acme-git
$ mottainai-cli org integrations map acme forgejo <id> acme-git acme-git/site=web
$ mottainai-cli org integrations create acme gitlab --set-file token=gitlab.token
$ mottainai-cli org integrations map acme gitlab <id> 42 acme/platform/site=web
```
