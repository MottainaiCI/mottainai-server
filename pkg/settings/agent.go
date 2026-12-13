/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package setting

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const defaultNodeIDFile = ".mottainai-agent-node-id"

var nodeIDRegex = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

// GetToken returns the agent token: agent.token or the content of
// agent.token_file.
func (a *AgentConfig) GetToken() (string, error) {
	if t := strings.TrimSpace(a.Token); t != "" {
		return t, nil
	}
	if a.TokenFile == "" {
		return "", errors.New("missing agent token: set agent.token or agent.token_file")
	}
	data, err := os.ReadFile(a.TokenFile)
	if err != nil {
		return "", fmt.Errorf("error on read agent token file: %w", err)
	}
	t := strings.TrimSpace(string(data))
	if t == "" {
		return "", fmt.Errorf("empty agent token file %s", a.TokenFile)
	}
	return t, nil
}

// GetNodeIDFile returns the path of the file with the node id.
func (a *AgentConfig) GetNodeIDFile() string {
	if a.NodeIDFile != "" {
		return a.NodeIDFile
	}
	// The build path is cleaned by the healthcheck: the file is
	// stored in the parent directory.
	base := filepath.Clean(a.BuildPath)
	if a.BuildPath == "" {
		base = "."
	}
	return filepath.Join(filepath.Dir(base), defaultNodeIDFile)
}

// ResolveNodeID returns the node id of the agent. The node id identifies
// the agent process on the server (with the agent token) so it must be
// stable across restarts:
//   - agent.force_agent_id if defined;
//   - the id stored in agent.node_id_file;
//   - a new random id stored in agent.node_id_file (when create is true).
func (a *AgentConfig) ResolveNodeID(create bool) (string, error) {
	if a.ForceAgentId != "" {
		return a.ForceAgentId, nil
	}
	f := a.GetNodeIDFile()
	data, err := os.ReadFile(f)
	if err == nil {
		id := strings.TrimSpace(string(data))
		if !nodeIDRegex.MatchString(id) {
			return "", fmt.Errorf("invalid node id in %s", f)
		}
		return id, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("error on read node id file %s: %w", f, err)
	}
	if !create {
		return "", fmt.Errorf("node id file %s not found: start the agent first", f)
	}

	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	id := hex.EncodeToString(b)
	if err := os.MkdirAll(filepath.Dir(f), 0755); err != nil {
		return "", fmt.Errorf("error on create directory of node id file: %w", err)
	}
	if err := os.WriteFile(f, []byte(id+"\n"), 0644); err != nil {
		return "", fmt.Errorf("error on write node id file %s: %w", f, err)
	}
	return id, nil
}
