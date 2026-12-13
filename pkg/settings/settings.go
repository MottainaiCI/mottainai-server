/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package setting

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	v "github.com/spf13/viper"
	"gopkg.in/yaml.v2"
)

const (
	MOTTAINAI_VERSION    = "0.3.0"
	MOTTAINAI_ENV_PREFIX = "MOTTAINAI"
	MOTTAINAI_CONFIGNAME = "mottainai-server"
	MOTTAINAI_CONFIGPATH = "/etc/mottainai"

	Timeformat = "20060102150405"
)

var (
	BuildTime      string
	BuildCommit    string
	BuildGoVersion string
)

// Web UI Settings
type WebConfig struct {
	Protocol  string `mapstructure:"protocol" json:"protocol,omitempty" yaml:"protocol,omitempty"`
	AppSubURL string `mapstructure:"url" json:"url,omitempty" yaml:"url,omitempty"`
	HTTPAddr  string `mapstructure:"listenaddress" json:"listenaddress,omitempty" yaml:"listenaddress,omitempty"`
	HTTPPort  string `mapstructure:"port" json:"port,omitempty" yaml:"port,omitempty"`

	AppName              string `mapstructure:"application_name" json:"application_name,omitempty" yaml:"application_name,omitempty"`
	AppBrandingLogo      string `mapstructure:"application_branding_logo" json:"application_branding_logo,omitempty" yaml:"application_branding_logo,omitempty"`
	AppBrandingLogoSmall string `mapstructure:"application_branding_logo_small" json:"application_branding_logo_small,omitempty" yaml:"application_branding_logo_small,omitempty"`
	AppBrandingFavicon   string `mapstructure:"application_branding_favicon" json:"application_branding_favicon,omitempty" yaml:"application_branding_favicon,omitempty"`

	// TODO: TO rename in API URL
	AppURL string `mapstructure:"application_url" json:"application_url,omitempty" yaml:"application_url,omitempty"`

	StaticRootPath string `mapstructure:"root_path" json:"root_path,omitempty" yaml:"root_path,omitempty"`

	AccessControlAllowOrigin string `mapstructure:"access_control_allow_origin" json:"access_control_allow_origin,omitempty" yaml:"access_control_allow_origin,omitempty"`

	// WebHook Parameters
	EmbedWebHookServer bool `mapstructure:"embed_webhookserver" json:"embed_webhookserver,omitempty" yaml:"embed_webhookserver,omitempty"`
	// File with the id of the server instance (generated on the first
	// start): the id is stable across restarts. Every server process
	// on the same node needs its own file.
	InstanceIDFile         string `mapstructure:"instance_id_file" json:"instance_id_file,omitempty" yaml:"instance_id_file,omitempty"`
	AccessToken            string `mapstructure:"access_token" json:"access_token,omitempty" yaml:"access_token,omitempty"`
	WebHookGitHubTokenUser string `mapstructure:"github_token_user" json:"github_token_user,omitempty" yaml:"github_token_user,omitempty"`

	WebHookToken string `mapstructure:"webhook_token" json:"webhook_token,omitempty" yaml:"webhook_token,omitempty"`

	// Git forges integration (commit status reporting).
	// GitHub uses github_token_user as API token.
	WebHookGitLabURL     string `mapstructure:"gitlab_url" json:"gitlab_url,omitempty" yaml:"gitlab_url,omitempty"`
	WebHookGitLabToken   string `mapstructure:"gitlab_token" json:"gitlab_token,omitempty" yaml:"gitlab_token,omitempty"`
	WebHookGiteaURL      string `mapstructure:"gitea_url" json:"gitea_url,omitempty" yaml:"gitea_url,omitempty"`
	WebHookGiteaToken    string `mapstructure:"gitea_token" json:"gitea_token,omitempty" yaml:"gitea_token,omitempty"`
	WebHookForgejoURL    string `mapstructure:"forgejo_url" json:"forgejo_url,omitempty" yaml:"forgejo_url,omitempty"`
	WebHookForgejoToken  string `mapstructure:"forgejo_token" json:"forgejo_token,omitempty" yaml:"forgejo_token,omitempty"`
	WebHookStatusContext string `mapstructure:"webhook_status_context" json:"webhook_status_context,omitempty" yaml:"webhook_status_context,omitempty"`

	LockPath     string `mapstructure:"lock_path" json:"lock_path,omitempty" yaml:"lock_path,omitempty"`
	UploadTmpDir string `mapstructure:"upload_tmpdir" json:"upload_tmpdir,omitempty" yaml:"upload_tmpdir,omitempty"`

	HealthCheckInterval int `mapstructure:"healthcheck_interval" json:"healthcheck_interval,omitempty" yaml:"healthcheck_interval,omitempty"`
	TaskDeadline        int `mapstructure:"task_deadline" json:"task_deadline,omitempty" yaml:"task_deadline,omitempty"`
	NodeDeadline        int `mapstructure:"node_deadline" json:"node_deadline,omitempty" yaml:"node_deadline,omitempty"`

	// Key (at least 32 chars, e.g. base64 of 32+ random bytes) used to
	// sign and encrypt the session cookies. The sessions are stateless
	// cookies: all the server instances must share the same key. When
	// empty a random key is generated at start (the sessions are lost on
	// restart and aren't shared between instances).
	SessionKey string `mapstructure:"session_key" json:"session_key,omitempty" yaml:"session_key,omitempty"`
	// SameSite of the session cookie: lax (default), strict or none.
	// Use none (it requires https) when the dashboard is on another site
	// (another registrable domain) than the server; the dashboards on a
	// subdomain of the same domain work with lax.
	SessionSameSite string `mapstructure:"session_same_site" json:"session_same_site,omitempty" yaml:"session_same_site,omitempty"`
	// Validity of the API tokens of the users: a duration like 90d or
	// 720h. token_default_ttl is used when the token is created without
	// expiration (empty: never, or token_max_ttl when defined);
	// token_max_ttl is the max validity (empty: unlimited).
	TokenDefaultTTL string `mapstructure:"token_default_ttl" json:"token_default_ttl,omitempty" yaml:"token_default_ttl,omitempty"`
	TokenMaxTTL     string `mapstructure:"token_max_ttl" json:"token_max_ttl,omitempty" yaml:"token_max_ttl,omitempty"`
	// Validity of the sessions in seconds (default 14 days).
	SessionMaxAge int `mapstructure:"session_max_age" json:"session_max_age,omitempty" yaml:"session_max_age,omitempty"`

	//Pagination
	MaxPageSize int `mapstructure:"max_page_size" json:"max_page_size,omitempty" yaml:"max_page_size,omitempty"`
}

type StorageConfig struct {
	Type string `mapstructure:"type" json:"type" yaml:"type"`

	ArtefactPath  string `mapstructure:"artefact_path" json:"artefact_path,omitempty" yaml:"artefact_path,omitempty"`
	NamespacePath string `mapstructure:"namespace_path" json:"namespace_path,omitempty" yaml:"namespace_path,omitempty"`
	StoragePath   string `mapstructure:"storage_path" json:"storage_path,omitempty" yaml:"storage_path,omitempty"`

	// Default TTL (seconds) of the Cache-Control header of the files of
	// the namespaces (overridable per namespace). 0 means "no-cache":
	// the clients and the CDN revalidate the files with the ETag.
	NamespaceCacheTTL int `mapstructure:"namespace_cache_ttl" json:"namespace_cache_ttl" yaml:"namespace_cache_ttl"`

	// Encrypt the storage files downloaded by the agents with the key
	// exchanged on task setup (server side).
	// Master key (base64, at least 32 bytes, like lxd-compose
	// security.key) used to seal the storage tickets returned to the
	// agents. When empty a random key is generated at server start
	// (valid only for the process lifetime and a single server instance).
	EncryptionKey string `mapstructure:"encryption_key" json:"encryption_key,omitempty" yaml:"encryption_key,omitempty"`
	// Argon2id options used to derive the file and ticket keys
	// (lxd-compose DKA options).
	EncryptionDKA StorageEncryptionDKA `mapstructure:"encryption_dka" json:"encryption_dka" yaml:"encryption_dka"`
	// Validity of the storage tickets in seconds. When 0
	// web.task_deadline is used (6h when also 0).
	EncryptionTicketTTL int `mapstructure:"encryption_ticket_ttl" json:"encryption_ticket_ttl,omitempty" yaml:"encryption_ticket_ttl,omitempty"`

	// S3 backend options. Used when type is "s3".
	S3 S3Config `mapstructure:"s3" json:"s3,omitempty" yaml:"s3,omitempty"`

	// Quotas of the directories of organizations and namespaces.
	Quota QuotaConfig `mapstructure:"quota" json:"quota,omitempty" yaml:"quota,omitempty"`

	// Additional backends of the namespaces (name -> backend): a
	// namespace created with a backend stores its files there (e.g. the
	// critical namespaces on the default S3 backend, the others on a
	// local directory exposed with rsync). The other areas and the
	// namespaces without a backend use the default backend (type).
	NamespaceBackends map[string]NamespaceBackendConfig `mapstructure:"namespace_backends" json:"namespace_backends,omitempty" yaml:"namespace_backends,omitempty"`
}

// NamespaceBackendConfig is an additional backend of the namespaces.
type NamespaceBackendConfig struct {
	// dir or s3
	Type string `mapstructure:"type" json:"type" yaml:"type"`
	// Root directory of the namespaces (type dir).
	Path string `mapstructure:"path" json:"path,omitempty" yaml:"path,omitempty"`
	// S3 options (type s3).
	S3 S3Config `mapstructure:"s3" json:"s3,omitempty" yaml:"s3,omitempty"`
}

// StorageEncryptionDKA contains the Argon2id (derived key) options.
type StorageEncryptionDKA struct {
	TimeIterations uint32 `mapstructure:"time_iterations" json:"time_iterations" yaml:"time_iterations"`
	// Memory in KiB
	MemoryUsage uint32 `mapstructure:"memory_usage" json:"memory_usage" yaml:"memory_usage"`
	KeyLength   uint32 `mapstructure:"key_length" json:"key_length" yaml:"key_length"`
	Parallelism uint8  `mapstructure:"parallelism" json:"parallelism" yaml:"parallelism"`
}

type S3Config struct {
	Endpoint  string `mapstructure:"endpoint" json:"endpoint,omitempty" yaml:"endpoint,omitempty"`
	Region    string `mapstructure:"region" json:"region,omitempty" yaml:"region,omitempty"`
	Bucket    string `mapstructure:"bucket" json:"bucket,omitempty" yaml:"bucket,omitempty"`
	AccessKey string `mapstructure:"access_key" json:"access_key,omitempty" yaml:"access_key,omitempty"`
	SecretKey string `mapstructure:"secret_key" json:"secret_key,omitempty" yaml:"secret_key,omitempty"`
	// Optional prefix applied to every object key.
	Prefix string `mapstructure:"prefix" json:"prefix,omitempty" yaml:"prefix,omitempty"`
	UseSSL bool   `mapstructure:"use_ssl" json:"use_ssl,omitempty" yaml:"use_ssl,omitempty"`
	// Use path-style requests (needed by Silo/MinIO and others S3 compatible services).
	PathStyle bool `mapstructure:"path_style" json:"path_style,omitempty" yaml:"path_style,omitempty"`
	// Create the bucket if it doesn't exist.
	CreateBucket bool `mapstructure:"create_bucket" json:"create_bucket,omitempty" yaml:"create_bucket,omitempty"`
	// A bucket for every organization (<bucket_prefix><org>): the
	// objects of the organization (namespaces, org storages, artefacts)
	// are stored in its bucket, the personal storages in bucket. The
	// buckets are created on the first write.
	BucketPerOrg bool   `mapstructure:"bucket_per_org" json:"bucket_per_org,omitempty" yaml:"bucket_per_org,omitempty"`
	BucketPrefix string `mapstructure:"bucket_prefix" json:"bucket_prefix,omitempty" yaml:"bucket_prefix,omitempty"`
	// When > 0 downloads are served through a presigned URL valid for N seconds
	// instead of being proxied by the server (the clients must reach the
	// endpoint: with 0 the server proxies all the downloads and the S3
	// service could stay on an internal network).
	PresignedTTLSec int `mapstructure:"presigned_ttl_sec" json:"presigned_ttl_sec,omitempty" yaml:"presigned_ttl_sec,omitempty"`

	// Endpoint (host[:port]) of the presigned URLs when the clients reach
	// the service with another host (public domain, other network): the
	// URLs are signed for this host (SigV4 signs the host). It must route
	// to the same S3 service. Default: endpoint.
	PresignEndpoint string `mapstructure:"presign_endpoint" json:"presign_endpoint,omitempty" yaml:"presign_endpoint,omitempty"`
	PresignUseSSL   *bool  `mapstructure:"presign_use_ssl" json:"presign_use_ssl,omitempty" yaml:"presign_use_ssl,omitempty"`

	// STS: the presigned URLs are signed with temporary credentials of a
	// role (AssumeRole) instead of the credentials of the backend.
	STS S3STSConfig `mapstructure:"sts" json:"sts,omitempty" yaml:"sts,omitempty"`

	// Base URL reachable by the clients of the managed public buckets of
	// the namespaces (<public_url>/<bucket>/<file>), e.g. a CDN.
	PublicURL string `mapstructure:"public_url" json:"public_url,omitempty" yaml:"public_url,omitempty"`

	// Dedicated buckets of the namespaces (managed or external).
	NamespaceBuckets S3NamespaceBucketsConfig `mapstructure:"namespace_buckets" json:"namespace_buckets,omitempty" yaml:"namespace_buckets,omitempty"`
}

// S3STSConfig configures the temporary credentials of the presigned
// URLs (AWS STS AssumeRole, supported by Ceph RGW, RustFS, MinIO/Silo).
type S3STSConfig struct {
	Enable bool `mapstructure:"enable" json:"enable,omitempty" yaml:"enable,omitempty"`
	// STS endpoint (URL): default the S3 endpoint.
	Endpoint string `mapstructure:"endpoint" json:"endpoint,omitempty" yaml:"endpoint,omitempty"`
	RoleARN  string `mapstructure:"role_arn" json:"role_arn,omitempty" yaml:"role_arn,omitempty"`
	// Duration of the temporary credentials (Go duration, default 1h):
	// it must be greater than presigned_ttl_sec.
	Duration string `mapstructure:"duration" json:"duration,omitempty" yaml:"duration,omitempty"`
	// Optional inline policy that restricts the role (e.g. s3:GetObject).
	Policy string `mapstructure:"policy" json:"policy,omitempty" yaml:"policy,omitempty"`
}

// S3NamespaceBucketsConfig configures the dedicated buckets of the
// namespaces: managed (created by Mottainai) or external (existing
// buckets used as they are).
type S3NamespaceBucketsConfig struct {
	// Managed allows the buckets created by Mottainai (name from the
	// template or explicit).
	Managed        bool   `mapstructure:"managed" json:"managed,omitempty" yaml:"managed,omitempty"`
	BucketTemplate string `mapstructure:"bucket_template" json:"bucket_template,omitempty" yaml:"bucket_template,omitempty"`
	// PublicDirect allows the namespaces s3_public_direct: the downloads
	// are redirected to the bucket readable without token.
	PublicDirect bool `mapstructure:"public_direct" json:"public_direct,omitempty" yaml:"public_direct,omitempty"`
	// VerifyPublic checks with an anonymous request that the bucket is
	// really readable (default true).
	VerifyPublic *bool `mapstructure:"verify_public" json:"verify_public,omitempty" yaml:"verify_public,omitempty"`
	// External buckets usable by the namespaces (name -> bucket).
	External map[string]S3ExternalBucket `mapstructure:"external" json:"external,omitempty" yaml:"external,omitempty"`
}

// IsVerifyPublic returns true if the public buckets are verified.
func (c S3NamespaceBucketsConfig) IsVerifyPublic() bool {
	return c.VerifyPublic == nil || *c.VerifyPublic
}

// S3ExternalBucket is an existing bucket (not administered by
// Mottainai) usable by the namespaces.
type S3ExternalBucket struct {
	// Bucket name (default the name of the entry).
	Bucket string `mapstructure:"bucket" json:"bucket,omitempty" yaml:"bucket,omitempty"`
	// Prefix of the objects inside the bucket.
	Prefix string `mapstructure:"prefix" json:"prefix,omitempty" yaml:"prefix,omitempty"`
	// URL of the prefix reachable by the clients (public buckets).
	PublicURL string `mapstructure:"public_url" json:"public_url,omitempty" yaml:"public_url,omitempty"`
	// Credentials of the bucket (default the credentials of the backend).
	AccessKey string `mapstructure:"access_key" json:"access_key,omitempty" yaml:"access_key,omitempty"`
	SecretKey string `mapstructure:"secret_key" json:"secret_key,omitempty" yaml:"secret_key,omitempty"`
	Region    string `mapstructure:"region" json:"region,omitempty" yaml:"region,omitempty"`
	// Public: the bucket (prefix) is readable without token.
	Public bool `mapstructure:"public" json:"public,omitempty" yaml:"public,omitempty"`
}

type DatabaseConfig struct {
	DBEngine string `mapstructure:"engine" json:"engine" yaml:"engine"`

	Endpoints    []string `mapstructure:"db_endpoints" json:"db_endpoints,omitempty" yaml:"db_endpoints,omitempty"`
	User         string   `mapstructure:"db_user" json:"db_user,omitempty" yaml:"db_user,omitempty"`
	DatabaseName string   `mapstructure:"db_name" json:"db_name,omitempty" yaml:"db_name,omitempty"`
	Password     string   `mapstructure:"db_password" json:"db_password,omitempty" yaml:"db_password,omitempty"`
	CertPath     string   `mapstructure:"db_certpath" json:"db_certpath,omitempty" yaml:"db_certpath,omitempty"`
	KeyPath      string   `mapstructure:"db_keypath" json:"db_keypath,omitempty" yaml:"db_keypath,omitempty"`

	// MongoDB options. Used when engine is "mongodb".
	// Example: mongodb://user:pass@host1:27017,host2:27017/?replicaSet=rs0
	MongoURI         string `mapstructure:"mongo_uri" json:"mongo_uri,omitempty" yaml:"mongo_uri,omitempty"`
	MongoTimeoutSec  int    `mapstructure:"mongo_timeout_sec" json:"mongo_timeout_sec,omitempty" yaml:"mongo_timeout_sec,omitempty"`
	MongoMaxPoolSize uint64 `mapstructure:"mongo_max_pool_size" json:"mongo_max_pool_size,omitempty" yaml:"mongo_max_pool_size,omitempty"`
	MongoTLSCAFile   string `mapstructure:"mongo_tls_ca" json:"mongo_tls_ca,omitempty" yaml:"mongo_tls_ca,omitempty"`
}

type AgentConfig struct {
	SecretKey        string `mapstructure:"secret_key" json:"secret_key,omitempty" yaml:"secret_key,omitempty"`
	BuildPath        string `mapstructure:"build_path" json:"build_path" yaml:"build_path"`
	AgentConcurrency int    `mapstructure:"concurrency" json:"concurrency,omitempty" yaml:"concurrency,omitempty"`
	// Agent token of the organization (mta_<id>_<secret>). Alternatively
	// TokenFile is the path of a file that contains the token.
	Token     string `mapstructure:"token" json:"token,omitempty" yaml:"token,omitempty"`
	TokenFile string `mapstructure:"token_file" json:"token_file,omitempty" yaml:"token_file,omitempty"`
	// File where the agent stores its node id to keep it stable across
	// restarts. Default: <dir of build_path>/.mottainai-agent-node-id
	NodeIDFile string `mapstructure:"node_id_file" json:"node_id_file,omitempty" yaml:"node_id_file,omitempty"`
	// Node id resolved at runtime (see ResolveNodeID): it isn't a
	// configuration option.
	NodeID            string         `mapstructure:"-" json:"-" yaml:"-"`
	PrivateQueue      int            `mapstructure:"private_queue" json:"private_queue,omitempty" yaml:"private_queue,omitempty"`
	StandAlone        bool           `mapstructure:"standalone" json:"standalone,omitempty" yaml:"standalone,omitempty"`
	DownloadRateLimit int64          `mapstructure:"download_speed_limit" json:"download_speed_limit,omitempty" yaml:"download_speed_limit,omitempty"`
	UploadRateLimit   int64          `mapstructure:"upload_speed_limit" json:"upload_speed_limit,omitempty" yaml:"upload_speed_limit,omitempty"`
	Queues            map[string]int `mapstructure:"queues" json:"queues,omitempty" yaml:"queues,omitempty"`
	UploadChunkSize   int            `mapstructure:"upload_chunk_size" json:"upload_chunk_size,omitempty" yaml:"upload_chunk_size,omitempty"`
	// Transfer of artefacts and namespaces: files (a request per file)
	// or tar (a tar stream per tree, with transfer_compression: none,
	// gz, zstd, xz, bz2).
	TransferMode        string   `mapstructure:"transfer_mode" json:"transfer_mode,omitempty" yaml:"transfer_mode,omitempty"`
	TransferCompression string   `mapstructure:"transfer_compression" json:"transfer_compression,omitempty" yaml:"transfer_compression,omitempty"`
	SupportedExecutors  []string `mapstructure:"executor" json:"executor,omitempty" yaml:"executor,omitempty"`
	ForceAgentId        string   `mapstructure:"force_agent_id" json:"force_agent_id,omitempty" yaml:"force_agent_id,omitempty"`

	// List of command to execute before execute a task
	PreTaskHookExec []string `mapstructure:"pre_task_hook_exec" json:"pre_task_hook_exec,omitempty" yaml:"pre_task_hook_exec,omitempty"`

	DockerEndpoint    string   `mapstructure:"docker_endpoint" json:"docker_endpoint,omitempty" yaml:"docker_endpoint,omitempty"`
	DockerKeepImg     bool     `mapstructure:"docker_keepimg" json:"docker_keepimg,omitempty" yaml:"docker_keepimg,omitempty"`
	DockerPriviledged bool     `mapstructure:"docker_privileged" json:"docker_privileged,omitempty" yaml:"docker_privileged,omitempty"`
	DockerInDocker    bool     `mapstructure:"docker_in_docker" json:"docker_in_docker,omitempty" yaml:"docker_in_docker,omitempty"`
	DockerEndpointDiD string   `mapstructure:"docker_in_docker_endpoint" json:"docker_in_docker_endpoint,omitempty" yaml:"docker_in_docker_endpoint,omitempty"`
	DockerCaps        []string `mapstructure:"docker_caps" json:"docker_caps,omitempty" yaml:"docker_caps,omitempty"`
	DockerCapsDrop    []string `mapstructure:"docker_caps_drop" json:"docker_caps_drop,omitempty" yaml:"docker_caps_drop,omitempty"`
	DefaultTaskQuota  string   `mapstructure:"default_task_quota" json:"default_task_quota,omitempty" yaml:"default_task_quota,omitempty"`

	KubeConfigPath   string `mapstructure:"kubeconfig" json:"kubeconfig,omitempty" yaml:"kubeconfig,omitempty"`
	KubeNamespace    string `mapstructure:"kube_namespace" json:"kube_namespace,omitempty" yaml:"kube_namespace,omitempty"`
	KubeStorageClass string `mapstructure:"kube_storageclass" json:"kube_storageclass,omitempty" yaml:"kube_storageclass,omitempty"`
	KubeDropletImage string `mapstructure:"kube_droplet_image" json:"kube_droplet_image,omitempty" yaml:"kube_droplet_image,omitempty"`

	LxdEndpoint            string            `mapstructure:"lxd_endpoint" json:"lxd_endpoint,omitempty" yaml:"lxd_endpoint,omitempty"`
	LxdConfigDir           string            `mapstructure:"lxd_config_dir" json:"lxd_config_dir,omitempty" yaml:"lxd_config_dir,omitempty"`
	LxdDisableLocal        bool              `mapstructure:"lxd_disable_local" json:"lxd_disable_local,omitempty" yaml:"lxd_disable_local,omitempty"`
	LxdExcludedRemotes     []string          `mapstructure:"lxd_excluded_remotes" json:"lxd_excluded_remotes,omitempty" yaml:"lxd_excluded_remotes,omitempty"`
	LxdProfiles            []string          `mapstructure:"lxd_profiles" json:"lxd_profiles,omitempty" yaml:"lxd_profiles,omitempty"`
	LxdEphemeralContainers bool              `mapstructure:"lxd_ephemeral_containers" json:"lxd_ephemeral_containers,omitempty" yaml:"lxd_ephemeral_containers,omitempty"`
	LxdCacheRegistry       map[string]string `mapstructure:"lxd_cache_registry" json:"lxd_cache_registry,omitempty" yaml:"lxd_cache_registry,omitempty"`

	// ssh executor (ssh-compose library): the tasks are executed on the
	// remotes defined in <ssh_config_dir>/config.yml (ssh-compose format,
	// optionally encrypted with ssh_config_key). The remote of the task
	// is defined by the task field remote (default: ssh_default_remote or
	// the default-remote of the config). The files of the task are copied
	// under ssh_build_path/<task id> (or the option mottainai_remote_tpath
	// of the remote) and removed at the end of the task.
	SshConfigDir     string `mapstructure:"ssh_config_dir" json:"ssh_config_dir,omitempty" yaml:"ssh_config_dir,omitempty"`
	SshConfigKey     string `mapstructure:"ssh_config_key" json:"ssh_config_key,omitempty" yaml:"ssh_config_key,omitempty"`
	SshDefaultRemote string `mapstructure:"ssh_default_remote" json:"ssh_default_remote,omitempty" yaml:"ssh_default_remote,omitempty"`
	SshBuildPath     string `mapstructure:"ssh_build_path" json:"ssh_build_path,omitempty" yaml:"ssh_build_path,omitempty"`
	// Shell used on the remote to read the task script from stdin.
	SshShell string `mapstructure:"ssh_shell" json:"ssh_shell,omitempty" yaml:"ssh_shell,omitempty"`
	// Keep the task directory on the remote (debug). The secret files
	// are always removed.
	SshKeepWorkdir bool `mapstructure:"ssh_keep_workdir" json:"ssh_keep_workdir,omitempty" yaml:"ssh_keep_workdir,omitempty"`

	CacheRegistryCredentials map[string]string `mapstructure:"cache_registry" json:"cache_registry,omitempty" yaml:"cache_registry,omitempty"`

	HealthCheckExec      []string `mapstructure:"health_check_exec" json:"health_check_exec,omitempty" yaml:"health_check_exec,omitempty"`
	HealthCheckCleanPath []string `mapstructure:"health_check_clean_path" json:"health_check_clean_path,omitempty" yaml:"health_check_clean_path,omitempty"`
}

type GeneralConfig struct {
	Debug         bool   `mapstructure:"debug" json:"debug,omitempty" yaml:"debug,omitempty"`
	LogFile       string `mapstructure:"logfile" json:"logfile,omitempty" yaml:"logfile,omitempty"`
	LogLevel      string `mapstructure:"loglevel" json:"loglevel,omitempty" yaml:"loglevel,omitempty" `
	TLSCert       string `mapstructure:"tls_cert" json:"tls_cert,omitempty" yaml:"tls_cert,omitempty"`
	TLSKey        string `mapstructure:"tls_key" json:"tls_key,omitempty" yaml:"tls_key,omitempty"`
	ClientTimeout int    `mapstructure:"client_timeout" json:"client_timeout,omitempty" yaml:"client_timeout,omitempty"`
}

type Config struct {
	Viper *v.Viper `json:"-" yaml:"-"`

	// ConfigNotFound is true when the configuration file wasn't found:
	// the configuration contains only the defaults and the environment.
	ConfigNotFound bool `mapstructure:"-" json:"-" yaml:"-"`

	General  GeneralConfig  `mapstructure:"general" json:"general,omitempty" yaml:"general,omitempty"`
	Web      WebConfig      `mapstructure:"web" json:"web,omitempty" yaml:"web,omitempty"`
	Storage  StorageConfig  `mapstructure:"storage" json:"storage,omitempty" yaml:"storage,omitempty"`
	Database DatabaseConfig `mapstructure:"db" json:"db,omitempty" yaml:"db,omitempty"`
	Agent    AgentConfig    `mapstructure:"agent" json:"agent,omitempty" yaml:"agent,omitempty"`
	Stats    StatsConfig    `mapstructure:"stats" json:"stats,omitempty" yaml:"stats,omitempty"`
	Audit    AuditConfig    `mapstructure:"audit" json:"audit,omitempty" yaml:"audit,omitempty"`
	Swagger  SwaggerConfig  `mapstructure:"swagger" json:"swagger,omitempty" yaml:"swagger,omitempty"`
	Auth     AuthConfig     `mapstructure:"auth" json:"auth,omitempty" yaml:"auth,omitempty"`
}

func (c *Config) GetWeb() *WebConfig {
	return &c.Web
}

func (c *Config) GetStorage() *StorageConfig {
	return &c.Storage
}

func (c *StorageConfig) GetS3() *S3Config {
	return &c.S3
}

func (c *Config) GetDatabase() *DatabaseConfig {
	return &c.Database
}

func (c *Config) GetAgent() *AgentConfig {
	return &c.Agent
}

func (c *Config) GetGeneral() *GeneralConfig {
	return &c.General
}

func (c *Config) GenDefault() {
	GenDefault(c.Viper)
}

func NewConfig(viper *v.Viper) *Config {
	if viper == nil {
		viper = v.New()
	}

	GenDefault(viper)
	return &Config{Viper: viper}
}

func GenDefault(viper *v.Viper) {

	genSectionsDefault(viper)

	viper.SetDefault("web.protocol", "http")
	viper.SetDefault("web.url", "/")
	viper.SetDefault("web.listenaddress", "127.0.0.1")
	viper.SetDefault("web.port", "9090")
	viper.SetDefault("web.application_name", "Mottainai")
	viper.SetDefault("web.application_url", "http://127.0.0.1:9090")
	viper.SetDefault("web.root_path", "./")
	viper.SetDefault("web.access_control_allow_origin", "*")
	viper.SetDefault("web.embed_webhookserver", true)
	viper.SetDefault("web.instance_id_file", DefaultInstanceIDFile)
	viper.SetDefault("web.access_token", "")
	viper.SetDefault("web.github_token_user", "")
	viper.SetDefault("web.github_oauth_client_id", "")
	viper.SetDefault("web.github_oauth_client_secret", "")
	viper.SetDefault("web.github_oauth_callback", "")
	viper.SetDefault("web.github_oauth_url", "")
	viper.SetDefault("web.github_oauth_api_url", "")
	viper.SetDefault("web.webhook_token", "")
	viper.SetDefault("web.gitlab_url", "https://gitlab.com")
	viper.SetDefault("web.gitlab_token", "")
	viper.SetDefault("web.gitea_url", "")
	viper.SetDefault("web.gitea_token", "")
	viper.SetDefault("web.forgejo_url", "")
	viper.SetDefault("web.forgejo_token", "")
	viper.SetDefault("web.webhook_status_context", "mottainai")
	viper.SetDefault("web.lock_path", "/srv/mottainai/lock")
	viper.SetDefault("web.upload_tmpdir", "/var/tmp")
	viper.SetDefault("web.task_deadline", 21600) // 6h
	viper.SetDefault("web.node_deadline", 21600)
	viper.SetDefault("web.healthcheck_interval", 800)
	viper.SetDefault("web.session_key", "")
	viper.SetDefault("web.session_max_age", 60*60*24*14)
	viper.SetDefault("web.session_same_site", "lax")
	viper.SetDefault("web.token_default_ttl", "")
	viper.SetDefault("web.token_max_ttl", "")
	viper.SetDefault("web.max_page_size", 300)

	viper.SetDefault("storage.type", "dir")
	viper.SetDefault("storage.artefact_path", "./artefact")
	viper.SetDefault("storage.namespace_path", "./namespace")
	viper.SetDefault("storage.storage_path", "./storage")
	viper.SetDefault("storage.namespace_cache_ttl", 0)
	viper.SetDefault("storage.s3.endpoint", "")
	viper.SetDefault("storage.s3.region", "")
	viper.SetDefault("storage.s3.bucket", "mottainai")
	viper.SetDefault("storage.s3.access_key", "")
	viper.SetDefault("storage.s3.secret_key", "")
	viper.SetDefault("storage.s3.prefix", "")
	viper.SetDefault("storage.s3.use_ssl", true)
	viper.SetDefault("storage.s3.path_style", false)
	viper.SetDefault("storage.s3.create_bucket", false)
	viper.SetDefault("storage.s3.bucket_per_org", false)
	viper.SetDefault("storage.s3.bucket_prefix", "mottainai-")
	viper.SetDefault("storage.s3.presigned_ttl_sec", 0)

	viper.SetDefault("db.engine", "mongodb")
	viper.SetDefault("db.db_endpoints", []string{})
	viper.SetDefault("db.db_user", "")
	viper.SetDefault("db.db_name", "")
	viper.SetDefault("db.db_password", "")
	viper.SetDefault("db.db_certpath", "")
	viper.SetDefault("db.db_keypath", "")
	viper.SetDefault("db.mongo_uri", "mongodb://127.0.0.1:27017")
	viper.SetDefault("db.mongo_timeout_sec", 10)
	viper.SetDefault("db.mongo_max_pool_size", 0)
	viper.SetDefault("db.mongo_tls_ca", "")

	viper.SetDefault("agent.secret_key", "vvH5oXJCTwHNGcMe2EJWDUKg9yY6qx")
	viper.SetDefault("agent.build_path", "/srv/mottainai/build")
	viper.SetDefault("agent.concurrency", 1)
	// The defaults are needed to permit the lookup of the env variables
	// (MOTTAINAI_AGENT__TOKEN, MOTTAINAI_AGENT__TOKEN_FILE).
	viper.SetDefault("agent.token", "")
	viper.SetDefault("agent.token_file", "")
	viper.SetDefault("agent.node_id_file", "")
	viper.SetDefault("agent.force_agent_id", "")
	viper.SetDefault("agent.transfer_mode", "files")
	viper.SetDefault("agent.transfer_compression", "zstd")
	viper.SetDefault("agent.private_queue", 1)
	viper.SetDefault("agent.standalone", false)
	viper.SetDefault("agent.upload_speed_limit", 0)
	viper.SetDefault("agent.download_speed_limit", 0)
	viper.SetDefault("agent.upload_chunk_size", 512)

	viper.SetDefault("agent.queues", map[string]int{})
	viper.SetDefault("agent.cache_registry", map[string]int{})

	viper.SetDefault("agent.docker_endpoint", "unix:///var/run/docker.sock")
	viper.SetDefault("agent.docker_keepimg", true)
	viper.SetDefault("agent.docker_privileged", false)
	viper.SetDefault("agent.docker_in_docker", false)
	viper.SetDefault("agent.docker_in_docker_endpoint", "/var/run/docker.sock")
	viper.SetDefault("agent.docker_caps", []string{"SYS_PTRACE"})
	viper.SetDefault("agent.docker_caps_drop", []string{})
	viper.SetDefault("agent.kubeconfig", "")
	viper.SetDefault("agent.kube_namespace", "default")
	viper.SetDefault("agent.kube_storageclass", "standard")
	viper.SetDefault("agent.default_task_quota", "100Gi")
	viper.SetDefault("agent.kube_droplet_image", "busybox:latest")

	viper.SetDefault("agent.lxd_endpoint", "")
	viper.SetDefault("agent.lxd_config_dir", "/srv/mottainai/lxc/")
	viper.SetDefault("agent.lxd_ephemeral_containers", true)
	viper.SetDefault("agent.lxd_disable_local", false)
	viper.SetDefault("agent.lxd_profiles", []string{})
	viper.SetDefault("agent.lxd_excluded_remotes", []string{})
	viper.SetDefault("agent.lxd_cache_registry", map[string]int{})
	viper.SetDefault("agent.ssh_config_dir", "/srv/mottainai/ssh-compose/")
	viper.SetDefault("agent.ssh_config_key", "")
	viper.SetDefault("agent.ssh_default_remote", "")
	viper.SetDefault("agent.ssh_build_path", "/var/tmp/mottainai")
	viper.SetDefault("agent.ssh_shell", "/bin/sh")
	viper.SetDefault("agent.ssh_keep_workdir", false)

	viper.SetDefault("agent.health_check_clean_path", []string{})
	viper.SetDefault("agent.health_check_exec", []string{})

	viper.SetDefault("agent.pre_task_hook_exec", []string{})
	viper.SetDefault("agent.executor", []string{})

	viper.SetDefault("general.tls_cert", "")
	viper.SetDefault("general.tls_key", "")
	viper.SetDefault("general.debug", false)
	viper.SetDefault("general.logfile", "")
	viper.SetDefault("general.client_timeout", 360)
	viper.SetDefault("general.loglevel", "info")
}

// IsConfigNotFound returns true for the errors of viper when the
// configuration file doesn't exist.
func IsConfigNotFound(err error) bool {
	var nf v.ConfigFileNotFoundError
	return errors.As(err, &nf) || errors.Is(err, fs.ErrNotExist)
}

// ReadConfig reads the configuration file (or the remote configuration)
// of the viper instance. A missing file isn't an error (notFound is true):
// the configuration uses the defaults and the environment. An invalid
// file is an error.
func ReadConfig(vp *v.Viper) (notFound bool, err error) {
	if vp.InConfig("etcd-config") && vp.GetBool("etcd-config") {
		return false, vp.ReadRemoteConfig()
	}
	if err := vp.ReadInConfig(); err != nil {
		if IsConfigNotFound(err) {
			return true, nil
		}
		file := vp.ConfigFileUsed()
		if file == "" {
			return false, fmt.Errorf("invalid configuration: %w", err)
		}
		return false, fmt.Errorf("invalid configuration file %s: %w", file, err)
	}
	return false, nil
}

// Unmarshal reads the configuration file and the environment. A missing
// configuration file isn't an error (see ConfigNotFound); an invalid file
// is an error.
func (c *Config) Unmarshal() error {
	notFound, err := ReadConfig(c.Viper)
	if err != nil {
		return err
	}
	c.ConfigNotFound = notFound
	return c.Viper.Unmarshal(&c)
}

// WarnIfConfigNotFound prints a warning on stderr when the configuration
// file wasn't found.
func (c *Config) WarnIfConfigNotFound(name string) {
	if c.ConfigNotFound {
		file := c.Viper.GetString("config")
		fmt.Fprintf(os.Stderr,
			"WARNING: configuration file %s not found: %s uses the defaults and the environment variables\n",
			file, name)
	}
}

func (c *WebConfig) GetProtocol() string {
	return c.Protocol
}

func (c *WebConfig) BuildAbsURL(pattern string) string {
	path := strings.TrimRight(c.AppURL, "/")
	return path + pattern
}

func (c *WebConfig) BuildURI(pattern string) string {
	var path string = c.AppSubURL
	if path[len(path)-1:] == "/" {
		if len(path) == 1 {
			path = ""
		} else {
			path = path[0 : len(path)-1]
		}
	}
	if len(pattern) != 0 && pattern[0:1] != "/" {
		pattern = "/" + pattern
	}
	return path + pattern
}

func (c *WebConfig) CompareURI(requestURI, pattern string) bool {
	// TODO: Complete handle of complete URL with schema http://...

	url := c.BuildURI(pattern)
	if url == requestURI {
		return true
	}
	return false
}

func (c *WebConfig) HasPrefixURL(requestURI, prefix string) bool {
	// TODO: Complete handle of complete URL with schema http://...

	url := c.BuildURI(prefix)

	if strings.HasPrefix(requestURI, url) {
		return true
	}

	return false
}

/*
Return path of resource without application prefix.
*/
func (c *WebConfig) NormalizePath(requestPath string) (string, error) {
	var ans = requestPath
	if c.AppSubURL == "/" {
		return requestPath, nil
	}

	if len(c.AppSubURL) > len(requestPath) {
		return "", errors.New("Invalid path")
	}

	if strings.HasPrefix(requestPath, c.AppSubURL) {
		ans = requestPath[len(c.AppSubURL):]
		if !strings.HasPrefix(ans, "/") {
			ans = "/" + ans
		}
	}

	return ans, nil
}

func (c *WebConfig) GroupAppPath() string {
	var ans string
	if c.AppSubURL == "/" {
		ans = ""
	} else if strings.HasSuffix(c.AppSubURL, "/") {
		ans = c.AppSubURL[0 : len(c.AppSubURL)-1]
	} else {
		ans = c.AppSubURL
	}

	return ans
}

func (c *WebConfig) String() string {
	w := *c
	w.redact()
	data, _ := yaml.Marshal(&w)
	return string(data)
}

// redact replaces the session key of the (copied) web config.
func (c *WebConfig) redact() {
	if c.SessionKey != "" {
		c.SessionKey = redactedSecret
	}
}

func (c *GeneralConfig) String() string {
	data, _ := yaml.Marshal(c)
	return string(data)
}

// redactedSecret is printed in place of the credentials.
const redactedSecret = "<redacted>"

// redact replaces the credentials of the (copied) agent config.
func (a *AgentConfig) redact() {
	if a.Token != "" {
		a.Token = redactedSecret
	}
	if a.SshConfigKey != "" {
		a.SshConfigKey = redactedSecret
	}
}

func (c *AgentConfig) String() string {
	a := *c
	a.redact()
	data, _ := yaml.Marshal(&a)
	return string(data)
}

// String returns the configuration in YAML format without the agent
// credentials (use Yaml() for the full configuration).
func (c *Config) String() string {
	cp := *c
	cp.Agent.redact()
	cp.Web.redact()
	cp.Auth = cp.Auth.redacted()
	data, _ := yaml.Marshal(&cp)
	return string(data)
}

func (c *Config) Yaml() ([]byte, error) {
	return yaml.Marshal(c)
}

// QuotaConfig enables the quotas of the directories of organizations
// and namespaces (storage.quota).
type QuotaConfig struct {
	Enable bool `mapstructure:"enable" json:"enable" yaml:"enable"`
	// zfs, btrfs, xfs (dir backend) or app (accounting of the
	// application, also for s3).
	Provider string `mapstructure:"provider" json:"provider,omitempty" yaml:"provider,omitempty"`
	// Default limits (e.g. 50G; empty: no default quota).
	DefaultOrg       string `mapstructure:"default_org" json:"default_org,omitempty" yaml:"default_org,omitempty"`
	DefaultNamespace string `mapstructure:"default_namespace" json:"default_namespace,omitempty" yaml:"default_namespace,omitempty"`
	// Areas of the quotas of the organizations: namespaces, storages,
	// artefacts (default namespaces and storages).
	OrgAreas []string `mapstructure:"org_areas" json:"org_areas,omitempty" yaml:"org_areas,omitempty"`
	// Interval (seconds) of the full recalculation of the usage of the
	// app provider (default 600).
	RescanSec int `mapstructure:"rescan_sec" json:"rescan_sec,omitempty" yaml:"rescan_sec,omitempty"`
	// zfs: root dataset of every area, mounted on the path of the area.
	ZFSDatasets map[string]string `mapstructure:"zfs_datasets" json:"zfs_datasets,omitempty" yaml:"zfs_datasets,omitempty"`
	// xfs: mountpoint of the filesystem of every area (default findmnt).
	XFSMountpoints map[string]string `mapstructure:"xfs_mountpoints" json:"xfs_mountpoints,omitempty" yaml:"xfs_mountpoints,omitempty"`
}
