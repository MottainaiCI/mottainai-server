/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package agenttasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
	"unicode"
)

const (
	// MaxTaskSecrets is the max number of secrets of a task.
	MaxTaskSecrets = 64
	// SecretsContainerDir is the directory where the secret files are
	// available inside the containers (env MOTTAINAI_SECRETS_DIR).
	SecretsContainerDir = "/run/mottainai-secrets"
)

var envNameRegexp = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// SecretRef is a secret requested by a task. The secret is delivered to
// the agent at the task bootstrap (see pkg/storagecrypt) and injected as
// environment variable (Env) or as file (File, relative to the secrets
// directory). Exactly one of Env/File must be set.
type SecretRef struct {
	// Name of the secret.
	Name string `json:"name" yaml:"name" bson:"name"`
	// Environment variable.
	Env string `json:"env,omitempty" yaml:"env,omitempty" bson:"env,omitempty"`
	// File relative to the secrets directory.
	File string `json:"file,omitempty" yaml:"file,omitempty" bson:"file,omitempty"`
}

func (s SecretRef) String() string {
	if s.Env != "" {
		return s.Name + " (env " + s.Env + ")"
	}
	return s.Name + " (file " + s.File + ")"
}

// ValidSecretEnv returns true if the name is a valid environment variable.
func ValidSecretEnv(name string) bool { return envNameRegexp.MatchString(name) }

// ValidSecretFile returns true if the path is a clean relative path
// without "..": the file can't escape the secrets directory.
func ValidSecretFile(p string) bool {
	if p == "" || len(p) > 255 || strings.HasPrefix(p, "/") || strings.Contains(p, "\\") {
		return false
	}
	if path.Clean(p) != p || p == "." {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	for _, r := range p {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// Validate checks the reference.
func (s SecretRef) Validate() error {
	if strings.TrimSpace(s.Name) == "" || len(s.Name) > 256 {
		return errors.New("invalid secret: missing or too long name")
	}
	for _, r := range s.Name {
		if unicode.IsControl(r) {
			return fmt.Errorf("invalid secret name %q", s.Name)
		}
	}
	switch {
	case s.Env != "" && s.File != "":
		return fmt.Errorf("secret %s: only one of env and file is allowed", s.Name)
	case s.Env == "" && s.File == "":
		return fmt.Errorf("secret %s: one of env or file is required", s.Name)
	case s.Env != "" && !ValidSecretEnv(s.Env):
		return fmt.Errorf("secret %s: invalid environment variable %q", s.Name, s.Env)
	case s.File != "" && !ValidSecretFile(s.File):
		return fmt.Errorf("secret %s: invalid file %q (relative path without ..)", s.Name, s.File)
	}
	return nil
}

// ValidateSecrets checks the secrets of the task: valid references and
// no duplicated environment variables/files.
func ValidateSecrets(refs []SecretRef) error {
	if len(refs) > MaxTaskSecrets {
		return fmt.Errorf("too many secrets (max %d)", MaxTaskSecrets)
	}
	envs := map[string]bool{}
	files := map[string]bool{}
	for _, r := range refs {
		if err := r.Validate(); err != nil {
			return err
		}
		if r.Env != "" {
			if envs[r.Env] {
				return fmt.Errorf("duplicated secret environment variable %s", r.Env)
			}
			envs[r.Env] = true
		} else {
			if files[r.File] {
				return fmt.Errorf("duplicated secret file %s", r.File)
			}
			files[r.File] = true
		}
	}
	// A file can't be also a directory of another file.
	for f := range files {
		for d := path.Dir(f); d != "."; d = path.Dir(d) {
			if files[d] {
				return fmt.Errorf("secret file %s conflicts with %s", d, f)
			}
		}
	}
	return nil
}

// ValidateSecrets checks the secrets of the task. The privkey field
// (credentials of the source clone) is only the reference (name or id)
// of a secret: credentials in clear are refused.
func (t *Task) ValidateSecrets() error {
	if LooksLikeCredentials(t.PrivKey) {
		return errors.New("privkey must be the name of a secret, not the credentials")
	}
	return ValidateSecrets(t.Secrets)
}

// LooksLikeCredentials returns true if the value contains credentials
// (auth:<user>:<pass> or a PEM private key) instead of a secret reference.
func LooksLikeCredentials(v string) bool {
	v = strings.TrimSpace(v)
	return strings.HasPrefix(v, "auth:") || strings.HasPrefix(v, "-----BEGIN") ||
		strings.Contains(v, "\n")
}

// HasSecrets returns true if the task requests secrets (declared or
// the credentials of the source clone).
func (t *Task) HasSecrets() bool { return len(t.Secrets) > 0 }

// secretRefsFromValue converts the value of a task document (JSON-like
// map from the drivers or in-memory struct) to the references.
// SecretRefs are the secrets of a task. In the forms and in the maps
// they are JSON text.
type SecretRefs []SecretRef

// String returns the secrets as JSON ("" without secrets).
func (r SecretRefs) String() string {
	if len(r) == 0 {
		return ""
	}
	data, err := json.Marshal([]SecretRef(r))
	if err != nil {
		return ""
	}
	return string(data)
}

// UnmarshalFormValue parses the secrets of a form (JSON text).
func (r *SecretRefs) UnmarshalFormValue(text string) error {
	*r = nil
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var refs []SecretRef
	if err := json.Unmarshal([]byte(text), &refs); err != nil {
		return fmt.Errorf("invalid secrets: %w", err)
	}
	*r = refs
	return nil
}

func secretRefsFromValue(v interface{}) []SecretRef {
	ans := []SecretRef{}
	switch arr := v.(type) {
	case string:
		var refs SecretRefs
		if refs.UnmarshalFormValue(arr) == nil {
			return append(ans, refs...)
		}
	case SecretRefs:
		return append(ans, arr...)
	case []SecretRef:
		return append(ans, arr...)
	case []map[string]interface{}:
		for _, m := range arr {
			ans = append(ans, secretRefFromMap(m))
		}
	case []interface{}:
		for _, e := range arr {
			switch m := e.(type) {
			case map[string]interface{}:
				ans = append(ans, secretRefFromMap(m))
			case SecretRef:
				ans = append(ans, m)
			}
		}
	}
	return ans
}

func secretRefFromMap(m map[string]interface{}) SecretRef {
	r := SecretRef{}
	r.Name, _ = m["name"].(string)
	r.Env, _ = m["env"].(string)
	r.File, _ = m["file"].(string)
	return r
}
