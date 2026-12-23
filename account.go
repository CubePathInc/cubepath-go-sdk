package cubepath

import "context"

// AccountService handles the account of the token: who it acts for and which projects it reaches.
type AccountService interface {
	// Me returns the profile of the account behind the token (GET /account/me). The token needs the
	// account:read scope. For a token limited to projects, ProjectAccess lists the projects it reaches.
	Me(ctx context.Context) (*AccountMe, error)
}

// AccountMe is the part of GET /account/me the SDK models.
type AccountMe struct {
	ID                   int    `json:"id"`
	Username             string `json:"username"`
	Email                string `json:"email"`
	Role                 string `json:"role"`
	ActiveOrganizationID int    `json:"active_organization_id"`
	// ProjectAccess tells which projects the credential reaches; nil when the API did not send it.
	ProjectAccess *ProjectAccess `json:"project_access"`
}

// ProjectAccess is the project_access object of GET /account/me.
type ProjectAccess struct {
	// Mode is "all" (every project of the organization) or "selected" (only Projects).
	Mode     string                 `json:"mode"`
	Projects []ProjectAccessProject `json:"projects"`
	// TokenLimited is true when the token itself is limited to projects.
	TokenLimited bool `json:"token_limited"`
	// MaySpend is set for a project collaborator only: whether it may create resources that cost money.
	MaySpend *bool `json:"may_spend,omitempty"`
}

// ProjectAccessProject is one project of ProjectAccess.
type ProjectAccessProject struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	// Role is the level of a project collaborator in this project (viewer, editor, admin); empty otherwise.
	Role string `json:"role,omitempty"`
}

type accountService struct {
	client *Client
}

func (s *accountService) Me(ctx context.Context) (*AccountMe, error) {
	var me AccountMe
	if err := s.client.get(ctx, "/account/me", &me); err != nil {
		return nil, err
	}
	return &me, nil
}
