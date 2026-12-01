package utils_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tinyauthapp/tinyauth/internal/utils"
)

func TestNormalizeBasePath(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
		wantErr  bool
	}{
		{name: "empty", input: "", expected: ""},
		{name: "root", input: "/", expected: ""},
		{name: "no leading slash", input: "sso", expected: "/sso"},
		{name: "trailing slash", input: "/sso/", expected: "/sso"},
		{name: "nested", input: "/a/b/", expected: "/a/b"},
		{name: "whitespace", input: "  /sso  ", expected: "/sso"},
		{name: "dot segments", input: "/a/../b", wantErr: true},
		{name: "double slash", input: "/a//b", wantErr: true},
		{name: "query", input: "/a?b", wantErr: true},
		{name: "fragment", input: "/a#b", wantErr: true},
		{name: "backslash", input: `/a\b`, wantErr: true},
		{name: "space", input: "/a b", wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := utils.NormalizeBasePath(test.input)
			if test.wantErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.expected, result)
		})
	}
}

func TestComposeAppURL(t *testing.T) {
	assert.Equal(t, "https://example.com", utils.ComposeAppURL("https://example.com", ""))
	assert.Equal(t, "https://example.com/sso", utils.ComposeAppURL("https://example.com", "/sso"))
	assert.Equal(t, "https://example.com:8443/sso", utils.ComposeAppURL("https://example.com:8443", "/sso"))
}

func TestResolveAppURL(t *testing.T) {
	tests := []struct {
		name         string
		appURL       string
		basePath     string
		expectedURL  string
		expectedBase string
		wantErr      bool
	}{
		{
			name:         "root",
			appURL:       "https://example.com",
			expectedURL:  "https://example.com",
			expectedBase: "",
		},
		{
			name:         "subpath",
			appURL:       "https://example.com",
			basePath:     "/sso",
			expectedURL:  "https://example.com/sso",
			expectedBase: "/sso",
		},
		{
			name:         "port and normalization",
			appURL:       "https://example.com:8443",
			basePath:     "sso/",
			expectedURL:  "https://example.com:8443/sso",
			expectedBase: "/sso",
		},
		{
			name:     "app url with path",
			appURL:   "https://example.com/sso",
			basePath: "/sso",
			wantErr:  true,
		},
		{
			name:     "app url with query",
			appURL:   "https://example.com?x=1",
			wantErr:  true,
		},
		{
			name:     "invalid base path",
			appURL:   "https://example.com",
			basePath: "/a//b",
			wantErr:  true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			appURL, basePath, err := utils.ResolveAppURL(test.appURL, test.basePath)
			if test.wantErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.expectedURL, appURL)
			assert.Equal(t, test.expectedBase, basePath)
		})
	}
}