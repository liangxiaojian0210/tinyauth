package bootstrap

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/tinyauthapp/tinyauth/internal/model"
)

func TestLegacyConfigUsersConfigured(t *testing.T) {
	tests := []struct {
		name     string
		config   model.Config
		expected bool
	}{
		{
			name:     "no legacy config users",
			config:   model.Config{},
			expected: false,
		},
		{
			name: "users list configured",
			config: model.Config{
				Auth: model.AuthConfig{Users: []string{"alice:hash"}},
			},
			expected: true,
		},
		{
			name: "users file configured",
			config: model.Config{
				Auth: model.AuthConfig{UsersFile: "/run/secrets/users"},
			},
			expected: true,
		},
		{
			name: "user attributes configured",
			config: model.Config{
				Auth: model.AuthConfig{
					UserAttributes: map[string]model.UserAttributes{
						"alice": {Name: "Alice"},
					},
				},
			},
			expected: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.expected, legacyConfigUsersConfigured(&test.config))
		})
	}
}
