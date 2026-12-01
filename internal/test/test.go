package test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tinyauthapp/tinyauth/internal/model"
	"github.com/tinyauthapp/tinyauth/internal/repository"
	"golang.org/x/crypto/bcrypt"
)

var TestingTOTPSecret = "JPIEBDKJH6UGWJMX66RR3S55UFP2SGKK"

func CreateTestConfigs(t *testing.T) (model.Config, model.RuntimeConfig) {
	tempDir := t.TempDir()

	config := model.Config{
		UI: model.UIConfig{
			Title:                 "Tinyauth Test",
			ForgotPasswordMessage: "foo",
			BackgroundImage:       "/background.webp",
			WarningsEnabled:       true,
		},
		OAuth: model.OAuthConfig{
			AutoRedirect: "none",
		},
		OIDC: model.OIDCConfig{
			Clients: map[string]model.OIDCClientConfig{
				"test": {
					ClientID:            "some-client-id",
					ClientSecret:        "some-client-secret",
					TrustedRedirectURIs: []string{"https://test.example.com/callback"},
					Name:                "Test Client",
				},
				"trusted-test": {
					ClientID:            "trusted-client-id",
					ClientSecret:        "trusted-client-secret",
					TrustedRedirectURIs: []string{"https://trusted.example.com/callback"},
					Trusted:             true,
					Name:                "Trusted Test Client",
				},
			},
			PrivateKeyPath: filepath.Join(tempDir, "key.pem"),
			PublicKeyPath:  filepath.Join(tempDir, "key.pub"),
		},
		Auth: model.AuthConfig{
			SessionExpiry:   10,
			LoginTimeout:    10,
			LoginMaxRetries: 3,
			ACLs: model.ACLsConfig{
				Policy: "allow",
			},
			SubdomainsEnabled: true,
		},
		Database: model.DatabaseConfig{
			Path: filepath.Join(tempDir, "test.db"),
		},
		Resources: model.ResourcesConfig{
			Enabled: true,
			Path:    filepath.Join(tempDir, "resources"),
		},
		Apps: map[string]model.App{
			"app_path_allow": {
				Config: model.AppConfig{
					Domain: "path-allow.example.com",
				},
				Path: model.AppPath{
					Allow: "^/allowed$",
				},
			},
			"app_path_block": {
				Config: model.AppConfig{
					Domain: "path-block.example.com",
				},
				Path: model.AppPath{
					Block: "^/admin$",
				},
			},
			"app_acl_precedence_block": {
				Config: model.AppConfig{
					Domain: "acl-precedence-block.example.com",
				},
				Path: model.AppPath{
					Allow: "^/allowed$",
				},
				IP: model.AppIP{
					Block: []string{"10.10.10.10"},
				},
			},
			"app_acl_precedence_allow": {
				Config: model.AppConfig{
					Domain: "acl-precedence-allow.example.com",
				},
				Path: model.AppPath{
					Allow: "^/allowed$",
				},
				IP: model.AppIP{
					Allow: []string{"10.10.10.10"},
				},
			},
			"app_acl_precedence_global": {
				Config: model.AppConfig{
					Domain: "acl-precedence-global.example.com",
				},
				Path: model.AppPath{
					Allow: "^/allowed$",
				},
			},
			"app_acl_precedence_path_block": {
				Config: model.AppConfig{
					Domain: "acl-precedence-path-block.example.com",
				},
				Path: model.AppPath{
					Block: "^/private$",
				},
				IP: model.AppIP{
					Block: []string{"10.10.10.10"},
				},
			},
			"app_acl_precedence_bypass": {
				Config: model.AppConfig{
					Domain: "acl-precedence-bypass.example.com",
				},
				Path: model.AppPath{
					Allow: "^/allowed$",
				},
				IP: model.AppIP{
					Block:  []string{"10.10.10.10"},
					Bypass: []string{"10.10.10.10"},
				},
			},
			"app_user_allow": {
				Config: model.AppConfig{
					Domain: "user-allow.example.com",
				},
				Users: model.AppUsers{
					Allow: "testuser",
				},
			},
			"ip_bypass": {
				Config: model.AppConfig{
					Domain: "ip-bypass.example.com",
				},
				IP: model.AppIP{
					Bypass: []string{"10.10.10.10"},
				},
			},
			"ip_block": {
				Config: model.AppConfig{
					Domain: "ip-block.example.com",
				},
				IP: model.AppIP{
					Block: []string{"10.10.10.10"},
				},
			},
			"oauth_group": {
				Config: model.AppConfig{
					Domain: "oauth-group.example.com",
				},
				OAuth: model.AppOAuth{
					Whitelist: "testuser@example.com",
					Groups:    "group1,group2",
				},
			},
			"ldap_group": {
				Config: model.AppConfig{
					Domain: "ldap-group.example.com",
				},
				LDAP: model.AppLDAP{
					Groups: "group1,group2",
				},
			},
			"basic_auth": {
				Config: model.AppConfig{
					Domain: "basic-auth.example.com",
				},
				Response: model.AppResponse{
					BasicAuth: model.AppBasicAuth{
						Username: "test",
						Password: "password",
					},
				},
			},
			"response_headers": {
				Config: model.AppConfig{
					Domain: "response-headers.example.com",
				},
				Response: model.AppResponse{
					Headers: []string{"x-foo=bar"},
				},
			},
		},
	}

	runtime := model.RuntimeConfig{
		ConfiguredProviders: []model.Provider{
			{
				Name:  "Local",
				ID:    "local",
				OAuth: false,
			},
		},
		CookieDomain:             "example.com",
		AppURL:                   "https://tinyauth.example.com",
		SessionCookieName:        "tinyauth-session",
		TrustedProxiesConfigured: true,
	}

	return config, runtime
}

func SeedUsers(t *testing.T, store repository.Store) {
	t.Helper()

	password, err := bcrypt.GenerateFromPassword([]byte("password"), bcrypt.DefaultCost)
	require.NoError(t, err)

	colonPassword, err := bcrypt.GenerateFromPassword([]byte("pa:ss"), bcrypt.DefaultCost)
	require.NoError(t, err)

	users := []repository.CreateUserParams{
		{Username: "testuser", PasswordHash: string(password), Attributes: "{}"},
		{Username: "totpuser", PasswordHash: string(password), TotpSecret: TestingTOTPSecret, Attributes: "{}"},
		{Username: "attruser", PasswordHash: string(password), Attributes: `{"name":"Alice Smith","email":"alice@example.com"}`},
		{Username: "attrtotpuser", PasswordHash: string(password), TotpSecret: TestingTOTPSecret, Attributes: `{"name":"Bob Jones","email":"bob@example.com"}`},
		{Username: "colonuser", PasswordHash: string(colonPassword), Attributes: "{}"},
	}

	for _, user := range users {
		_, err := store.CreateUser(context.Background(), user)
		require.NoError(t, err)
	}
}
