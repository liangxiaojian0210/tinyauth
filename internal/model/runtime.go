package model

type RuntimeConfig struct {
	AppURL                   string
	BasePath                 string
	UUID                     string
	CookieDomain             string
	SessionCookieName        string
	OAuthSessionCookieName   string
	OAuthProviders           map[string]OAuthServiceConfig
	OAuthWhitelist           []string
	ConfiguredProviders      []Provider
	TrustedProxiesConfigured bool
}

type Provider struct {
	Name  string `json:"name"`
	ID    string `json:"id"`
	OAuth bool   `json:"oauth"`
}
