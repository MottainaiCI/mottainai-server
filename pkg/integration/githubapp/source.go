/*
Copyright © 2017-2026 Mottainai
See AUTHORS and LICENSE for the license details and contributors.
*/

package githubapp

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	ggithub "github.com/google/go-github/v93/github"

	integration "github.com/MottainaiCI/mottainai-server/pkg/integration"
)

// SourceRef returns the privkey of the tasks of a repository:
// integration:github-app:<app>:<installation>:<owner/repo>. The
// credentials of the clone are generated when the agent requests the
// secrets of the task: an installation token valid only for the
// repository with read permission on the contents (never stored).
func SourceRef(appID string, installationID int64, repo string) string {
	return integration.SourceRef(ProviderType, appID+":"+itoa(installationID)+":"+repo)
}

// RepoToken returns a token of the installation restricted to the
// repository (owner/name) with read permission on the contents.
func (c *Client) RepoToken(ctx context.Context, installationID int64, repo string) (string, error) {
	parts := strings.SplitN(repo, "/", 2)
	if len(parts) != 2 {
		return "", fmt.Errorf("invalid repository %s", repo)
	}
	gh, err := c.appClient()
	if err != nil {
		return "", err
	}
	it, _, err := gh.Apps.CreateInstallationToken(ctx, installationID, &ggithub.InstallationTokenOptions{
		Repositories: []string{parts[1]},
		Permissions:  &ggithub.InstallationPermissions{Contents: ggithub.Ptr("read")},
	})
	if err != nil {
		return "", fmt.Errorf("installation token: %w", err)
	}
	return it.GetToken(), nil
}

// SourceCredentials returns the credentials (auth:<user>:<token>) of a
// source reference (<app>:<installation>:<owner/repo>) for a task of
// the project: the repository must be
// mapped to the project of the task by an installation of an app of the
// organization.
func (s *Service) SourceCredentials(ctx context.Context, ref, orgID, projectID string) ([]byte, error) {
	parts := strings.SplitN(ref, ":", 3)
	if len(parts) != 3 {
		return nil, fmt.Errorf("invalid GitHub App source reference")
	}
	installationID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid GitHub App source reference")
	}
	app, err := s.LoadApp(parts[0])
	if err != nil || app.OrgID != orgID {
		return nil, fmt.Errorf("GitHub App of the source not found in the organization of the task")
	}
	t, err := s.Resolve(app, installationID, parts[2])
	if err != nil || t.Project.ID != projectID {
		return nil, fmt.Errorf("the repository %s isn't mapped to the project of the task", parts[2])
	}
	c, err := s.Client(app)
	if err != nil {
		return nil, err
	}
	token, err := c.RepoToken(ctx, installationID, parts[2])
	if err != nil {
		return nil, err
	}
	return []byte("auth:x-access-token:" + token), nil
}
