/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package blobstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	setting "github.com/MottainaiCI/mottainai-server/pkg/settings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	logrus "github.com/sirupsen/logrus"
)

type S3Backend struct {
	Client *minio.Client
	// Default bucket (and bucket of the objects without organization).
	Bucket string
	Prefix string
	Region string

	// Bucket per organization: <BucketPrefix><org>.
	BucketPerOrg bool
	BucketPrefix string

	// Root is set on the views of the dedicated buckets of the namespaces
	// (see NamespaceView): the key of the namespace whose files are
	// stored in <Bucket>/<Prefix>/<path relative to Root>.
	Root string

	// Configuration (dedicated buckets, presign, STS).
	cfg *setting.S3Config
	// Presign of the downloads (0: disabled, the server proxies).
	presignTTL time.Duration
	presign    *presigner
	// Base URL of the files of a public dedicated bucket (views).
	publicBase string
	// Operations on the bucket policies (replaced by the tests).
	setPolicy func(ctx context.Context, bucket, policy string) error

	bucketsMutex sync.Mutex
	buckets      map[string]bool
	views        map[string]*minio.Client
}

func NewS3Backend(cfg *setting.S3Config) (*S3Backend, error) {
	if cfg.Endpoint == "" {
		return nil, errors.New("storage.s3.endpoint is mandatory")
	}
	if cfg.Bucket == "" {
		return nil, errors.New("storage.s3.bucket is mandatory")
	}

	opts := &minio.Options{
		Secure: cfg.UseSSL,
		Region: cfg.Region,
	}
	if cfg.AccessKey != "" || cfg.SecretKey != "" {
		opts.Creds = credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, "")
	} else {
		// Use environment variables or IAM role
		opts.Creds = credentials.NewChainCredentials([]credentials.Provider{
			&credentials.EnvAWS{},
			&credentials.EnvMinio{},
			&credentials.IAM{},
		})
	}
	if cfg.PathStyle {
		opts.BucketLookup = minio.BucketLookupPath
	}

	client, err := minio.New(cfg.Endpoint, opts)
	if err != nil {
		return nil, fmt.Errorf("error on create s3 client: %w", err)
	}

	ans := &S3Backend{
		Client:       client,
		Bucket:       cfg.Bucket,
		Prefix:       strings.Trim(cfg.Prefix, "/"),
		Region:       cfg.Region,
		BucketPerOrg: cfg.BucketPerOrg,
		BucketPrefix: cfg.BucketPrefix,
		buckets:      map[string]bool{},
	}
	if ans.BucketPerOrg && ans.BucketPrefix == "" {
		ans.BucketPrefix = "mottainai-"
	}
	if err := ans.setup(cfg); err != nil {
		return nil, err
	}

	if cfg.CreateBucket {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		exists, err := client.BucketExists(ctx, cfg.Bucket)
		if err != nil {
			return nil, fmt.Errorf("error on check bucket %s: %w", cfg.Bucket, err)
		}
		if !exists {
			err = client.MakeBucket(ctx, cfg.Bucket, minio.MakeBucketOptions{
				Region: cfg.Region,
			})
			if err != nil {
				return nil, fmt.Errorf("error on create bucket %s: %w", cfg.Bucket, err)
			}
		}
	}

	return ans, nil
}

func (s *S3Backend) Type() string { return BackendS3 }

var bucketInvalidChars = regexp.MustCompile(`[^a-z0-9.-]`)

// OrgBucket returns the name of the bucket of an organization: the
// prefix and the name with the chars not admitted by S3 replaced (with
// an hash of the name when it's changed or too long, so two
// organizations never share a bucket).
func OrgBucket(prefix, org string) string {
	name := bucketInvalidChars.ReplaceAllString(strings.ToLower(org), "-")
	name = strings.Trim(name, ".-")
	if name != org || len(prefix)+len(name) > 63 || strings.Contains(name, "..") {
		h := sha256.Sum256([]byte(org))
		suffix := "-" + hex.EncodeToString(h[:4])
		max := 63 - len(prefix) - len(suffix)
		if len(name) > max {
			name = name[:max]
		}
		name = strings.Trim(strings.ReplaceAll(name, "..", "."), ".-") + suffix
	}
	return prefix + name
}

// KeyOrganization returns the organization of a key of an area (empty
// for the objects outside of the organizations).
func KeyOrganization(area Area, key string) string {
	parts := strings.Split(strings.Trim(key, "/"), "/")
	switch area {
	case AreaStorages:
		// org/<org>/... (users/<user>/... are personal storages)
		if len(parts) >= 2 && parts[0] == "org" {
			return parts[1]
		}
		return ""
	default:
		// <org>/<project>/...
		if len(parts) >= 1 && parts[0] != "" {
			return parts[0]
		}
	}
	return ""
}

// bucket returns the bucket of the key: the bucket of its organization
// (created on the first use) or the default bucket.
func (s *S3Backend) bucket(ctx context.Context, area Area, key string, create bool) (string, error) {
	if !s.BucketPerOrg {
		return s.Bucket, nil
	}
	org := KeyOrganization(area, key)
	if org == "" {
		return s.Bucket, nil
	}
	b := OrgBucket(s.BucketPrefix, org)
	s.bucketsMutex.Lock()
	known := s.buckets[b]
	s.bucketsMutex.Unlock()
	if known || !create {
		return b, nil
	}
	exists, err := s.Client.BucketExists(ctx, b)
	if err != nil {
		return "", fmt.Errorf("error on check bucket %s: %w", b, err)
	}
	if !exists {
		err := s.Client.MakeBucket(ctx, b, minio.MakeBucketOptions{Region: s.Region})
		if err != nil && minio.ToErrorResponse(err).Code != "BucketAlreadyOwnedByYou" {
			return "", fmt.Errorf("error on create bucket %s: %w", b, err)
		}
	}
	s.bucketsMutex.Lock()
	s.buckets[b] = true
	s.bucketsMutex.Unlock()
	return b, nil
}

// readBucket returns the bucket for the reads: a missing bucket of an
// organization is an empty tree.
func (s *S3Backend) readBucket(ctx context.Context, area Area, key string) (string, bool, error) {
	b, err := s.bucket(ctx, area, key, false)
	if err != nil || b == s.Bucket {
		return b, true, err
	}
	s.bucketsMutex.Lock()
	known := s.buckets[b]
	s.bucketsMutex.Unlock()
	if known {
		return b, true, nil
	}
	exists, err := s.Client.BucketExists(ctx, b)
	if err != nil {
		return "", false, err
	}
	if exists {
		s.bucketsMutex.Lock()
		s.buckets[b] = true
		s.bucketsMutex.Unlock()
	}
	return b, exists, nil
}

func (s *S3Backend) objectKey(area Area, key string) (string, error) {
	k, err := CleanKey(key)
	if err != nil {
		return "", err
	}
	if s.Root != "" {
		// Dedicated bucket of a namespace: the path relative to the
		// namespace (the whole bucket/prefix for the namespace).
		rel, err := s.relative(k)
		if err != nil {
			return "", err
		}
		return strings.Trim(path.Join(s.Prefix, rel), "/"), nil
	}
	if s.Prefix != "" {
		return path.Join(s.Prefix, string(area), k), nil
	}
	return path.Join(string(area), k), nil
}

// dirKey returns the key with a trailing slash used to match a tree.
func (s *S3Backend) dirKey(area Area, prefix string) (string, error) {
	k, err := s.objectKey(area, prefix)
	if err != nil {
		return "", err
	}
	if k == "" {
		// Root of a dedicated bucket without prefix: the whole bucket.
		return "", nil
	}
	return strings.TrimSuffix(k, "/") + "/", nil
}

func isNotFound(err error) bool {
	resp := minio.ToErrorResponse(err)
	return resp.Code == "NoSuchKey" || resp.StatusCode == 404
}

func (s *S3Backend) Put(ctx context.Context, area Area, key string, r io.Reader, size int64) error {
	k, err := s.objectKey(area, key)
	if err != nil {
		return err
	}
	if strings.HasSuffix(k, "/") || k == strings.TrimSuffix(s.areaPrefix(area), "/") {
		return fmt.Errorf("invalid empty key")
	}

	b, err := s.bucket(ctx, area, key, true)
	if err != nil {
		return err
	}
	// Keep the same semantic of the dir backend: a file can't replace
	// a "directory" (a prefix with objects).
	isDir, err := s.hasChildren(ctx, b, k)
	if err != nil {
		return err
	}
	if isDir {
		return fmt.Errorf("%w: unable to replace the directory %s with a file", ErrIsDir, key)
	}

	// The sha256 of the content is saved as user metadata: the sync
	// operations compare it without downloading the objects.
	body, sum, n, cleanup, err := spool(r)
	if err != nil {
		return err
	}
	defer cleanup()
	if size >= 0 && n != size {
		return fmt.Errorf("incomplete upload of %s: received %d bytes of %d", key, n, size)
	}

	// PutObject always replaces atomically an existing object.
	_, err = s.Client.PutObject(ctx, b, k, body, n, minio.PutObjectOptions{
		UserMetadata: map[string]string{MetadataSHA256: sum},
	})
	return err
}

// metadataValue returns a value of the user metadata.
func metadataValue(meta map[string]string, name string) string {
	for k, v := range meta {
		if strings.EqualFold(k, name) || strings.EqualFold(k, "X-Amz-Meta-"+name) {
			return v
		}
	}
	return ""
}

// metadataSHA256 returns the sha256 saved in the user metadata.
func metadataSHA256(meta map[string]string) string { return metadataValue(meta, MetadataSHA256) }

// PutSymlink writes an empty object with the target of the symlink in
// the metadata (the target is never resolved).
func (s *S3Backend) PutSymlink(ctx context.Context, area Area, key, target string) error {
	k, err := s.objectKey(area, key)
	if err != nil {
		return err
	}
	b, err := s.bucket(ctx, area, key, true)
	if err != nil {
		return err
	}
	isDir, err := s.hasChildren(ctx, b, k)
	if err != nil {
		return err
	}
	if isDir {
		return fmt.Errorf("%w: unable to replace the directory %s with a symlink", ErrIsDir, key)
	}
	_, err = s.Client.PutObject(ctx, b, k, strings.NewReader(""), 0, minio.PutObjectOptions{
		UserMetadata: map[string]string{
			MetadataSymlink: target,
			MetadataSHA256:  SymlinkChecksum(target),
		},
	})
	return err
}

// Checksum returns the sha256 of the metadata or it calculates (and
// saves) it reading the object.
func (s *S3Backend) Checksum(ctx context.Context, area Area, key string) (string, error) {
	info, err := s.Stat(ctx, area, key)
	if err != nil {
		return "", err
	}
	if info.SHA256 != "" {
		return info.SHA256, nil
	}
	sum, err := readCloserChecksum(ctx, s, area, key)
	if err != nil {
		return "", err
	}
	// Objects uploaded without metadata (e.g. by other tools): the hash
	// is saved with a copy over itself (replacing the metadata).
	k, _ := s.objectKey(area, key)
	b, _ := s.bucket(ctx, area, key, false)
	_, _ = s.Client.CopyObject(ctx,
		minio.CopyDestOptions{Bucket: b, Object: k, ReplaceMetadata: true,
			UserMetadata: map[string]string{MetadataSHA256: sum}},
		minio.CopySrcOptions{Bucket: b, Object: k},
	)
	return sum, nil
}

func (s *S3Backend) areaPrefix(area Area) string {
	if s.Prefix != "" {
		return path.Join(s.Prefix, string(area)) + "/"
	}
	return string(area) + "/"
}

// hasChildren returns true if there are objects under the key used as
// a directory.
func (s *S3Backend) hasChildren(ctx context.Context, bucket, k string) (bool, error) {
	lctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for obj := range s.Client.ListObjects(lctx, bucket, minio.ListObjectsOptions{
		Prefix:    k + "/",
		Recursive: true,
		MaxKeys:   1,
	}) {
		if obj.Err != nil {
			return false, obj.Err
		}
		return true, nil
	}
	return false, nil
}

func (s *S3Backend) Stat(ctx context.Context, area Area, key string) (*ObjectInfo, error) {
	k, err := s.objectKey(area, key)
	if err != nil {
		return nil, err
	}
	if k == "" {
		// The root of a dedicated bucket is a directory.
		return nil, ErrNotFound
	}
	b, exists, err := s.readBucket(ctx, area, key)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}
	info, err := s.Client.StatObject(ctx, b, k, minio.StatObjectOptions{})
	if err != nil {
		if isNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &ObjectInfo{
		Key:         key,
		Size:        info.Size,
		ModTime:     info.LastModified,
		ContentType: info.ContentType,
		SHA256:      metadataSHA256(info.UserMetadata),
		ETag:        strings.Trim(info.ETag, `"`),
		Symlink:     metadataValue(info.UserMetadata, MetadataSymlink),
	}, nil
}

func (s *S3Backend) Get(ctx context.Context, area Area, key string) (io.ReadCloser, *ObjectInfo, error) {
	info, err := s.Stat(ctx, area, key)
	if err != nil {
		return nil, nil, err
	}
	if info.Symlink != "" {
		return nil, info, ErrSymlink
	}
	k, _ := s.objectKey(area, key)
	b, _ := s.bucket(ctx, area, key, false)
	obj, err := s.Client.GetObject(ctx, b, k, minio.GetObjectOptions{})
	if err != nil {
		return nil, nil, err
	}
	return obj, info, nil
}

func (s *S3Backend) listKeys(ctx context.Context, bucket, prefix string, recursive bool) ([]minio.ObjectInfo, error) {
	ans := []minio.ObjectInfo{}
	for obj := range s.Client.ListObjects(ctx, bucket, minio.ListObjectsOptions{
		Prefix:    prefix,
		Recursive: recursive,
	}) {
		if obj.Err != nil {
			return nil, obj.Err
		}
		ans = append(ans, obj)
	}
	return ans, nil
}

func (s *S3Backend) List(ctx context.Context, area Area, prefix string) ([]string, error) {
	p, err := s.dirKey(area, prefix)
	if err != nil {
		return nil, err
	}
	b, exists, err := s.readBucket(ctx, area, prefix)
	if err != nil {
		return nil, err
	}
	ans := []string{}
	if !exists {
		return ans, nil
	}
	objs, err := s.listKeys(ctx, b, p, true)
	if err != nil {
		return nil, err
	}
	for _, o := range objs {
		if strings.HasSuffix(o.Key, "/") {
			// Directory placeholder
			continue
		}
		ans = append(ans, "/"+strings.TrimPrefix(o.Key, p))
	}
	sort.Strings(ans)
	return ans, nil
}

func (s *S3Backend) ListDirs(ctx context.Context, area Area) ([]string, error) {
	p, err := s.dirKey(area, "")
	if err != nil {
		return nil, err
	}
	// With the bucket per organization only the default bucket is
	// listed (the organizations are in the database).
	objs, err := s.listKeys(ctx, s.Bucket, p, false)
	if err != nil {
		return nil, err
	}
	ans := []string{}
	for _, o := range objs {
		if strings.HasSuffix(o.Key, "/") {
			ans = append(ans, strings.TrimSuffix(strings.TrimPrefix(o.Key, p), "/"))
		}
	}
	return ans, nil
}

func (s *S3Backend) Delete(ctx context.Context, area Area, prefix string) error {
	k, err := CleanKey(prefix)
	if err != nil {
		return err
	}
	if k == "" {
		return errors.New("refusing to delete the whole area")
	}

	// Remove the exact object if present
	ok, err := s.objectKey(area, k)
	if err != nil {
		return err
	}
	b, exists, err := s.readBucket(ctx, area, k)
	if err != nil || !exists {
		return err
	}
	if ok != "" {
		err = s.Client.RemoveObject(ctx, b, ok, minio.RemoveObjectOptions{})
		if err != nil && !isNotFound(err) {
			return err
		}
	}

	// Remove the tree
	p, _ := s.dirKey(area, k)
	objCh := make(chan minio.ObjectInfo)
	go func() {
		defer close(objCh)
		for obj := range s.Client.ListObjects(ctx, b, minio.ListObjectsOptions{
			Prefix:    p,
			Recursive: true,
		}) {
			if obj.Err != nil {
				return
			}
			objCh <- obj
		}
	}()

	for rerr := range s.Client.RemoveObjects(ctx, b, objCh, minio.RemoveObjectsOptions{}) {
		if rerr.Err != nil {
			return fmt.Errorf("error on remove %s: %w", rerr.ObjectName, rerr.Err)
		}
	}
	return nil
}

func (s *S3Backend) Copy(ctx context.Context, srcArea Area, srcPrefix string, dstArea Area, dstPrefix string) error {
	src, err := s.dirKey(srcArea, srcPrefix)
	if err != nil {
		return err
	}
	dst, err := s.dirKey(dstArea, dstPrefix)
	if err != nil {
		return err
	}

	srcB, exists, err := s.readBucket(ctx, srcArea, srcPrefix)
	if err != nil || !exists {
		return err
	}
	dstB, err := s.bucket(ctx, dstArea, dstPrefix, true)
	if err != nil {
		return err
	}

	objs, err := s.listKeys(ctx, srcB, src, true)
	if err != nil {
		return err
	}

	if len(objs) == 0 {
		// Try to copy a single object
		srcKey := strings.TrimSuffix(src, "/")
		if _, err := s.Client.StatObject(ctx, srcB, srcKey, minio.StatObjectOptions{}); err == nil {
			objs = append(objs, minio.ObjectInfo{Key: srcKey})
			src = srcKey
			dst = strings.TrimSuffix(dst, "/")
		}
	}

	for _, o := range objs {
		target := dst + strings.TrimPrefix(o.Key, src)
		_, err := s.Client.CopyObject(ctx,
			minio.CopyDestOptions{Bucket: dstB, Object: target},
			minio.CopySrcOptions{Bucket: srcB, Object: o.Key},
		)
		if err != nil {
			return fmt.Errorf("error on copy %s to %s: %w", o.Key, target, err)
		}
	}
	return nil
}

func (s *S3Backend) EnsureDir(ctx context.Context, area Area, prefix string) error {
	// Create a placeholder to permit ListDirs() to see empty namespaces
	// and storages.
	p, err := s.dirKey(area, prefix)
	if err != nil {
		return err
	}
	if p == "" {
		// Root of a dedicated bucket: the bucket exists.
		return nil
	}
	b, err := s.bucket(ctx, area, prefix, true)
	if err != nil {
		return err
	}
	_, err = s.Client.PutObject(ctx, b, p, strings.NewReader(""), 0,
		minio.PutObjectOptions{})
	return err
}

// PresignGet returns a presigned URL of the object when the backend
// enables the presign (presigned_ttl_sec > 0; ttl <= 0 uses it). The URL
// is signed for presign_endpoint and, with STS, with the temporary
// credentials of the role: when they aren't available the URL isn't
// returned (the server proxies the download), the credentials of the
// backend are never used in their place.
func (s *S3Backend) PresignGet(ctx context.Context, area Area, key string, ttl time.Duration) (string, error) {
	if ttl <= 0 {
		ttl = s.presignTTL
	}
	if ttl <= 0 || s.presign == nil {
		return "", nil
	}
	k, err := s.objectKey(area, key)
	if err != nil {
		return "", err
	}
	b, _ := s.bucket(ctx, area, key, false)
	client, err := s.presign.client(ttl)
	if err != nil {
		logrus.WithFields(logrus.Fields{"component": "blobstore", "error": err.Error()}).
			Warn("Presigned URL not available: the download is proxied")
		return "", nil
	}
	u, err := client.PresignedGetObject(ctx, b, k, ttl, url.Values{})
	if err != nil {
		return "", err
	}
	return u.String(), nil
}
