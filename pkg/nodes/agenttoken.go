/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package nodes

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// AgentTokenPrefix is the prefix of the agent tokens. It permits to
// distinguish them from the user tokens and to find them in leaked
// secrets scanners.
const AgentTokenPrefix = "mta_"

// AgentTokenHeader is the header used by the agent to authenticate:
//
//	Authorization: Agent mta_<id>_<secret>
//	X-Mottainai-Node-Id: <nodeid>
const (
	AgentAuthScheme = "Agent"
	NodeIDHeader    = "X-Mottainai-Node-Id"
)

var (
	ErrInvalidAgentToken = errors.New("invalid agent token")
	ErrAgentTokenRevoked = errors.New("agent token revoked")
	ErrAgentTokenExpired = errors.New("agent token expired")
)

// QueuesConfig is the configuration of the queues of an agent defined
// by an administrator: it overrides the configuration of the agent.
type QueuesConfig struct {
	Queues      map[string]int `json:"queues"`
	Concurrency int            `json:"concurrency"`
	UpdatedBy   string         `json:"updated_by,omitempty"`
	UpdatedTime string         `json:"updated_time,omitempty"`
}

func (q *QueuesConfig) Validate() error {
	if q == nil {
		return nil
	}
	if len(q.Queues) == 0 {
		return errors.New("at least one queue is required")
	}
	for k, v := range q.Queues {
		if strings.TrimSpace(k) == "" {
			return errors.New("invalid empty queue name")
		}
		if v < 0 {
			return fmt.Errorf("invalid max tasks %d for queue %s", v, k)
		}
	}
	if q.Concurrency < 0 {
		return fmt.Errorf("invalid concurrency %d", q.Concurrency)
	}
	return nil
}

// AgentToken is the credential of the agents of an organization. The
// nodes registered with the token belong to the organization and they
// can run only the tasks of its projects. Only the hash of the secret
// is stored.
type AgentToken struct {
	ID          string `json:"id"`
	OrgID       string `json:"organization_id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	KeyHash     string `json:"key_hash,omitempty"`

	CreatedBy   string `json:"created_by,omitempty"`
	CreatedTime string `json:"created_time,omitempty"`
	// RFC3339, empty means no expiration.
	ExpiresAt string `json:"expires_at,omitempty"`
	Revoked   bool   `json:"revoked"`
	LastUsed  string `json:"last_used,omitempty"`

	// Queues of all the nodes registered with the token. It overrides the
	// configuration of the agents (the node override wins).
	QueuesOverride *QueuesConfig `json:"queues_override,omitempty"`

	// ProjectsOverride restricts the nodes of the token to the tasks of
	// these projects (ids) of the organization. Nil: all the projects.
	ProjectsOverride *ProjectsConfig `json:"projects_override,omitempty"`
}

// ProjectsConfig is the list of the projects (ids) that the nodes of an
// agent token can run.
type ProjectsConfig struct {
	Projects    []string `json:"projects"`
	UpdatedBy   string   `json:"updated_by,omitempty"`
	UpdatedTime string   `json:"updated_time,omitempty"`
}

// AllowsProject returns true if the nodes of the token can run the tasks
// of the project (always without override).
func (t *AgentToken) AllowsProject(projectID string) bool {
	if t == nil || t.ProjectsOverride == nil {
		return true
	}
	for _, p := range t.ProjectsOverride.Projects {
		if p == projectID {
			return true
		}
	}
	return false
}

// GenerateAgentToken returns a new token with the secret in clear: the
// secret is returned only on creation.
func GenerateAgentToken(orgID, name string) (*AgentToken, string, error) {
	idb := make([]byte, 12)
	if _, err := rand.Read(idb); err != nil {
		return nil, "", err
	}
	sb := make([]byte, 32)
	if _, err := rand.Read(sb); err != nil {
		return nil, "", err
	}
	id := hex.EncodeToString(idb)
	secret := base64.RawURLEncoding.EncodeToString(sb)
	t := &AgentToken{
		ID:          id,
		OrgID:       orgID,
		Name:        name,
		KeyHash:     HashAgentSecret(secret),
		CreatedTime: time.Now().UTC().Format(time.RFC3339),
	}
	return t, AgentTokenPrefix + id + "_" + secret, nil
}

// ParseAgentToken splits the token in id and secret.
func ParseAgentToken(s string) (string, string, error) {
	if !strings.HasPrefix(s, AgentTokenPrefix) {
		return "", "", ErrInvalidAgentToken
	}
	s = strings.TrimPrefix(s, AgentTokenPrefix)
	idx := strings.Index(s, "_")
	if idx <= 0 || idx == len(s)-1 {
		return "", "", ErrInvalidAgentToken
	}
	id, secret := s[:idx], s[idx+1:]
	if _, err := hex.DecodeString(id); err != nil {
		return "", "", ErrInvalidAgentToken
	}
	return id, secret, nil
}

// IsAgentToken returns true if the string has the format of an agent token.
func IsAgentToken(s string) bool {
	_, _, err := ParseAgentToken(s)
	return err == nil
}

// HashAgentSecret returns the hash of the secret. The secret has 256 bit
// of entropy so a fast hash is enough.
func HashAgentSecret(secret string) string {
	h := sha256.Sum256([]byte("mottainai-agent-token-v1\x00" + secret))
	return hex.EncodeToString(h[:])
}

// Verify checks the secret and the validity of the token.
func (t *AgentToken) Verify(secret string, now time.Time) error {
	if t == nil || t.KeyHash == "" {
		return ErrInvalidAgentToken
	}
	if subtle.ConstantTimeCompare([]byte(t.KeyHash), []byte(HashAgentSecret(secret))) != 1 {
		return ErrInvalidAgentToken
	}
	if t.Revoked {
		return ErrAgentTokenRevoked
	}
	if t.ExpiresAt != "" {
		exp, err := time.Parse(time.RFC3339, t.ExpiresAt)
		if err != nil || !now.Before(exp) {
			return ErrAgentTokenExpired
		}
	}
	return nil
}

// Public returns the token without the hash of the secret.
func (t AgentToken) Public() AgentToken {
	t.KeyHash = ""
	return t
}

func NewAgentTokenFromMap(m map[string]interface{}) AgentToken {
	var ans AgentToken
	if data, err := json.Marshal(m); err == nil {
		json.Unmarshal(data, &ans)
	}
	return ans
}

// ToMap returns the document to store (without id).
func (t *AgentToken) ToMap() map[string]interface{} {
	ans := map[string]interface{}{}
	if data, err := json.Marshal(t); err == nil {
		json.Unmarshal(data, &ans)
	}
	delete(ans, "id")
	return ans
}
