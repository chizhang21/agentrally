package api

// PlatformConfig exposes installation capabilities, never connection credentials.
type PlatformConfig struct {
	ToolGateway IntegrationStatus `json:"toolGateway"`
	E2B         IntegrationStatus `json:"e2b"`
	E2BProfiles []string          `json:"e2bProfiles,omitempty"`
}

type IntegrationStatus struct {
	Enabled   bool   `json:"enabled"`
	PublicURL string `json:"publicURL,omitempty"`
}
