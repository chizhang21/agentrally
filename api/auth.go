package api

import "time"

type AgentGroupRole string

const (
	RoleOwner  AgentGroupRole = "Owner"
	RoleMember AgentGroupRole = "Member"
)

func (r AgentGroupRole) Valid() bool { return r == RoleOwner || r == RoleMember }

type User struct {
	ID                 string    `json:"id"`
	Username           string    `json:"username"`
	PlatformAdmin      bool      `json:"platformAdmin"`
	CreatedAt          time.Time `json:"createdAt"`
	Disabled           bool      `json:"disabled,omitempty"`
	MustChangePassword bool      `json:"mustChangePassword,omitempty"`
	AuthProvider       string    `json:"authProvider,omitempty"`
	DisplayName        string    `json:"displayName,omitempty"`
}
type Credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}
type LoginResult struct {
	User      User      `json:"user"`
	Token     string    `json:"token,omitempty"`
	CSRFToken string    `json:"csrfToken"`
	ExpiresAt time.Time `json:"expiresAt"`
}
type AgentGroupMember struct {
	User User           `json:"user"`
	Role AgentGroupRole `json:"role"`
}
type MemberUpdate struct {
	Role AgentGroupRole `json:"role"`
}

type UserCreate struct {
	Username      string `json:"username"`
	Password      string `json:"password"`
	PlatformAdmin bool   `json:"platformAdmin,omitempty"`
}
type UserUpdate struct {
	Disabled *bool `json:"disabled"`
}
type PasswordReset struct {
	Password string `json:"password"`
}
type PasswordChange struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}
type AuthConfig struct {
	RegistrationEnabled bool       `json:"registrationEnabled"`
	OIDC                *OIDCLogin `json:"oidc,omitempty"`
}

// OIDCLogin contains only public presentation data, never provider credentials.
type OIDCLogin struct {
	DisplayName string `json:"displayName"`
	LoginURL    string `json:"loginURL"`
}
