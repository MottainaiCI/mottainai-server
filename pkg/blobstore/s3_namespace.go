/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package blobstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gofrs/uuid"
	minio "github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"
)

// Modes of the dedicated buckets of the namespaces.
const (
	// BucketManaged: the bucket is created (and removed) by Mottainai,
	// that manages also its public policy.
	BucketManaged = "managed"
	// BucketExternal: an existing bucket (storage.s3.namespace_buckets.
	// external) used as it is: Mottainai never creates, removes or
	// changes it, it writes only the objects of the namespace.
	BucketExternal = "external"
)

var (
	// ErrBucketExists is returned creating a managed bucket that exists.
	ErrBucketExists = errors.New("the bucket already exists")

	bucketNameRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
)

// ValidBucketName checks the name of a S3 bucket (DNS compatible).
func ValidBucketName(name string) error {
	if !bucketNameRegex.MatchString(name) || strings.Contains(name, "..") {
		return fmt.Errorf("invalid bucket name %q (3-63 chars [a-z0-9.-])", name)
	}
	return nil
}

// BucketFromTemplate returns the name of a managed bucket from the
// template ({org}, {project}, {name}, {owner}) converted to a valid name.
func BucketFromTemplate(tmpl, org, project, name, owner string) string {
	if tmpl == "" {
		tmpl = "mtn-{org}-{project}-{name}"
	}
	r := strings.NewReplacer("{org}", org, "{project}", project, "{name}", name, "{owner}", owner)
	b := strings.ToLower(r.Replace(tmpl))
	b = regexp.MustCompile(`[^a-z0-9.-]+`).ReplaceAllString(b, "-")
	b = strings.Trim(b, "-.")
	if len(b) > 63 {
		b = strings.Trim(b[:63], "-.")
	}
	return b
}

// ---------------------------------------------------------------------
// Setup
// ---------------------------------------------------------------------

func (s *S3Backend) setup(cfg *setting.S3Config) error {
	c := *cfg
	s.cfg = &c
	s.views = map[string]*minio.Client{}
	s.setPolicy = func(ctx context.Context, bucket, policy string) error {
		return s.Client.SetBucketPolicy(ctx, bucket, policy)
	}
	// External buckets: valid names and no overlap with the objects of
	// the backend or of the other external buckets.
	type loc struct{ name, bucket, prefix string }
	locs := []loc{{"backend", cfg.Bucket, strings.Trim(cfg.Prefix, "/")}}
	for name, e := range cfg.NamespaceBuckets.External {
		b := e.Bucket
		if b == "" {
			b = name
		}
		if err := ValidBucketName(b); err != nil {
			return fmt.Errorf("external bucket %s: %w", name, err)
		}
		locs = append(locs, loc{name, b, strings.Trim(e.Prefix, "/")})
	}
	for i := range locs {
		for j := i + 1; j < len(locs); j++ {
			a, b := locs[i], locs[j]
			if a.bucket == b.bucket && prefixesOverlap(a.prefix, b.prefix) {
				return fmt.Errorf("the buckets %s and %s overlap (%s/%s, %s/%s)", a.name, b.name,
					a.bucket, a.prefix, b.bucket, b.prefix)
			}
		}
	}
	if cfg.PresignedTTLSec > 0 {
		s.presignTTL = time.Duration(cfg.PresignedTTLSec) * time.Second
		p, err := newPresigner(cfg)
		if err != nil {
			return err
		}
		s.presign = p
	}
	return nil
}

func prefixesOverlap(a, b string) bool {
	if a == "" || b == "" {
		return true
	}
	return a == b || strings.HasPrefix(a+"/", b+"/") || strings.HasPrefix(b+"/", a+"/")
}

// HasNamespaceBuckets returns true if the backend supports the dedicated
// buckets of the namespaces.
func (s *S3Backend) HasNamespaceBuckets() bool {
	return s.cfg != nil && (s.cfg.NamespaceBuckets.Managed || len(s.cfg.NamespaceBuckets.External) > 0)
}

// NamespaceBuckets returns the configuration of the dedicated buckets.
func (s *S3Backend) NamespaceBuckets() setting.S3NamespaceBucketsConfig {
	if s.cfg == nil {
		return setting.S3NamespaceBucketsConfig{}
	}
	return s.cfg.NamespaceBuckets
}

// Config returns the configuration of the backend.
func (s *S3Backend) Config() *setting.S3Config { return s.cfg }

// Presign returns the TTL of the presigned URLs and if they are signed
// with STS.
func (s *S3Backend) Presign() (time.Duration, bool) {
	return s.presignTTL, s.presign != nil && s.presign.sts != nil
}

// ---------------------------------------------------------------------
// Presign and STS
// ---------------------------------------------------------------------

// presigner signs the URLs for the presign endpoint with the credentials
// of the backend or with the temporary credentials of the STS role.
type presigner struct {
	endpoint string
	secure   bool
	region   string
	lookup   minio.BucketLookupType
	static   *credentials.Credentials
	sts      *credentials.STSAssumeRoleOptions
	stsURL   string
	duration time.Duration

	mu      sync.Mutex
	c       *minio.Client
	expires time.Time
}

func newPresigner(cfg *setting.S3Config) (*presigner, error) {
	p := &presigner{endpoint: cfg.PresignEndpoint, secure: cfg.UseSSL, region: cfg.Region}
	if p.endpoint == "" {
		p.endpoint = cfg.Endpoint
	}
	if cfg.PresignUseSSL != nil {
		p.secure = *cfg.PresignUseSSL
	}
	// With the region the signature is computed locally (no request to
	// the presign endpoint, that could be unreachable from the server).
	if p.region == "" {
		p.region = "us-east-1"
	}
	if cfg.PathStyle {
		p.lookup = minio.BucketLookupPath
	}
	if !cfg.STS.Enable {
		p.static = credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, "")
		return p, nil
	}
	if cfg.STS.RoleARN == "" {
		return nil, errors.New("storage.s3.sts.role_arn is mandatory")
	}
	p.duration = time.Hour
	if cfg.STS.Duration != "" {
		d, err := time.ParseDuration(cfg.STS.Duration)
		if err != nil {
			return nil, fmt.Errorf("invalid storage.s3.sts.duration: %w", err)
		}
		p.duration = d
	}
	if p.duration <= time.Duration(cfg.PresignedTTLSec)*time.Second {
		return nil, fmt.Errorf("storage.s3.sts.duration (%s) must be greater than presigned_ttl_sec (%ds)",
			p.duration, cfg.PresignedTTLSec)
	}
	p.stsURL = cfg.STS.Endpoint
	if p.stsURL == "" {
		scheme := "http"
		if cfg.UseSSL {
			scheme = "https"
		}
		p.stsURL = scheme + "://" + cfg.Endpoint
	}
	p.sts = &credentials.STSAssumeRoleOptions{
		AccessKey: cfg.AccessKey, SecretKey: cfg.SecretKey,
		RoleARN: cfg.STS.RoleARN, RoleSessionName: "mottainai-presign",
		Policy: cfg.STS.Policy, Location: cfg.Region,
		DurationSeconds: int(p.duration.Seconds()),
	}
	return p, nil
}

// client returns the client of the presigned URLs valid at least for
// ttl: the temporary credentials are renewed before the expiration.
func (p *presigner) client(ttl time.Duration) (*minio.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.c != nil && (p.sts == nil || time.Until(p.expires) > ttl+time.Minute) {
		return p.c, nil
	}
	creds := p.static
	if p.sts != nil {
		sts, err := credentials.NewSTSAssumeRole(p.stsURL, *p.sts)
		if err != nil {
			return nil, err
		}
		v, err := sts.Get()
		if err != nil {
			return nil, fmt.Errorf("sts assume role: %w", err)
		}
		creds = credentials.NewStaticV4(v.AccessKeyID, v.SecretAccessKey, v.SessionToken)
		p.expires = v.Expiration
		if p.expires.IsZero() {
			p.expires = time.Now().Add(p.duration)
		}
	}
	c, err := minio.New(p.endpoint, &minio.Options{Creds: creds, Secure: p.secure,
		Region: p.region, BucketLookup: p.lookup})
	if err != nil {
		return nil, err
	}
	p.c = c
	return c, nil
}

// ---------------------------------------------------------------------
// Views of the dedicated buckets
// ---------------------------------------------------------------------

func (s *S3Backend) relative(k string) (string, error) {
	switch {
	case k == s.Root:
		return "", nil
	case strings.HasPrefix(k, s.Root+"/"):
		return strings.TrimPrefix(k, s.Root+"/"), nil
	}
	return "", fmt.Errorf("the key %s isn't inside the namespace %s", k, s.Root)
}

// externalClient returns the client of an external bucket (credentials
// of the bucket or of the backend).
func (s *S3Backend) externalClient(name string, e setting.S3ExternalBucket) (*minio.Client, error) {
	if e.AccessKey == "" {
		return s.Client, nil
	}
	s.bucketsMutex.Lock()
	defer s.bucketsMutex.Unlock()
	if c, ok := s.views[name]; ok {
		return c, nil
	}
	opts := &minio.Options{Secure: s.cfg.UseSSL, Region: e.Region,
		Creds: credentials.NewStaticV4(e.AccessKey, e.SecretKey, "")}
	if opts.Region == "" {
		opts.Region = s.cfg.Region
	}
	if s.cfg.PathStyle {
		opts.BucketLookup = minio.BucketLookupPath
	}
	c, err := minio.New(s.cfg.Endpoint, opts)
	if err != nil {
		return nil, err
	}
	s.views[name] = c
	return c, nil
}

// NamespaceView returns the backend of the files of a namespace (root:
// key of the namespace in the area) on its dedicated bucket: the bucket
// of the managed mode or the name of the external bucket.
func (s *S3Backend) NamespaceView(root, mode, bucket string, public bool) (*S3Backend, error) {
	v := &S3Backend{Client: s.Client, Region: s.Region, Root: strings.Trim(root, "/"), cfg: s.cfg,
		presignTTL: s.presignTTL, presign: s.presign, setPolicy: s.setPolicy,
		buckets: map[string]bool{}, views: map[string]*minio.Client{}}
	switch mode {
	case BucketManaged:
		v.Bucket = bucket
		if public {
			v.publicBase = strings.TrimSuffix(s.cfg.PublicURL, "/") + "/" + bucket
		}
	case BucketExternal:
		e, ok := s.cfg.NamespaceBuckets.External[bucket]
		if !ok {
			return nil, fmt.Errorf("external bucket %s not configured", bucket)
		}
		c, err := s.externalClient(bucket, e)
		if err != nil {
			return nil, err
		}
		v.Client, v.Bucket, v.Prefix = c, e.Bucket, strings.Trim(e.Prefix, "/")
		if v.Bucket == "" {
			v.Bucket = bucket
		}
		if public {
			if e.PublicURL != "" {
				v.publicBase = strings.TrimSuffix(e.PublicURL, "/")
			} else {
				v.publicBase = strings.Trim(strings.TrimSuffix(s.cfg.PublicURL, "/")+"/"+v.Bucket+"/"+v.Prefix, "/")
			}
		}
	default:
		return nil, fmt.Errorf("invalid bucket mode %q", mode)
	}
	if public && v.publicBase == "" {
		return nil, errors.New("public_url isn't configured")
	}
	if public && !strings.Contains(v.publicBase, "://") {
		return nil, fmt.Errorf("invalid public url %q", v.publicBase)
	}
	return v, nil
}

// PublicURL returns the URL of the object on the public bucket (empty
// for the buckets that aren't public).
func (s *S3Backend) PublicURL(area Area, key string) string {
	if s.publicBase == "" || s.Root == "" {
		return ""
	}
	k, err := CleanKey(key)
	if err != nil {
		return ""
	}
	rel, err := s.relative(k)
	if err != nil || rel == "" {
		return ""
	}
	parts := strings.Split(rel, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return s.publicBase + "/" + strings.Join(parts, "/")
}

// ---------------------------------------------------------------------
// Administration of the managed buckets
// ---------------------------------------------------------------------

// CreateBucket creates a managed bucket (ErrBucketExists if it exists).
func (s *S3Backend) CreateBucket(ctx context.Context, bucket string) error {
	if err := ValidBucketName(bucket); err != nil {
		return err
	}
	exists, err := s.Client.BucketExists(ctx, bucket)
	if err != nil {
		return fmt.Errorf("error on check bucket %s: %w", bucket, err)
	}
	if exists {
		return fmt.Errorf("%w: %s", ErrBucketExists, bucket)
	}
	if err := s.Client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{Region: s.Region}); err != nil {
		return fmt.Errorf("error on create bucket %s: %w", bucket, err)
	}
	return nil
}

// RemoveBucket removes a managed bucket (the objects must be removed).
func (s *S3Backend) RemoveBucket(ctx context.Context, bucket string) error {
	err := s.Client.RemoveBucket(ctx, bucket)
	if err != nil && minio.ToErrorResponse(err).Code == "NoSuchBucket" {
		return nil
	}
	return err
}

// SetPolicyFunc replaces the operation that sets the bucket policies
// (services without the policy API and tests).
func (s *S3Backend) SetPolicyFunc(f func(ctx context.Context, bucket, policy string) error) {
	s.setPolicy = f
}

// PublicReadPolicy returns the policy that permits the anonymous read of
// the objects (no listing, no writes).
func PublicReadPolicy(bucket string) string {
	return `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":["*"]},` +
		`"Action":["s3:GetObject"],"Resource":["arn:aws:s3:::` + bucket + `/*"]}]}`
}

// SetPublicRead applies (public) or removes the anonymous read policy
// of a managed bucket.
func (s *S3Backend) SetPublicRead(ctx context.Context, bucket string, public bool) error {
	policy := ""
	if public {
		policy = PublicReadPolicy(bucket)
	}
	if err := s.setPolicy(ctx, bucket, policy); err != nil {
		return fmt.Errorf("error on set the policy of the bucket %s (with RustFS check the Public Access Block): %w",
			bucket, err)
	}
	return nil
}

// HTTPClient is the client of the anonymous checks of the public
// buckets (replaced by the tests).
var HTTPClient = &http.Client{Timeout: 30 * time.Second}

// VerifyPublic checks that the view is readable without credentials: a
// temporary object is written and read with an anonymous request to
// its public URL, then removed.
func (s *S3Backend) VerifyPublic(ctx context.Context) error {
	if s.publicBase == "" {
		return errors.New("the bucket isn't public")
	}
	id, _ := uuid.NewV4()
	name := ".mottainai-check-" + id.String()
	key := path.Join(s.Root, name)
	body := "mottainai " + id.String()
	if err := s.Put(ctx, AreaNamespaces, key, strings.NewReader(body), int64(len(body))); err != nil {
		return fmt.Errorf("the bucket isn't writable: %w", err)
	}
	defer s.Delete(ctx, AreaNamespaces, key)
	u := s.PublicURL(AreaNamespaces, key)
	resp, err := HTTPClient.Get(u)
	if err != nil {
		return fmt.Errorf("anonymous read of %s: %w", u, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if resp.StatusCode != http.StatusOK || string(data) != body {
		return fmt.Errorf("the bucket isn't readable without token (%s: %s)", u, resp.Status)
	}
	return nil
}
