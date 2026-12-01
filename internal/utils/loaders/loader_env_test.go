package loaders

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNormalizeEnvAliases(t *testing.T) {
	t.Run("alias only", func(t *testing.T) {
		got := normalizeEnvAliases([]string{"TINYAUTH_BASE_PATH=/sso"})
		assert.Contains(t, got, "TINYAUTH_BASEPATH=/sso")
	})

	t.Run("canonical only", func(t *testing.T) {
		input := []string{"TINYAUTH_BASEPATH=/sso"}
		got := normalizeEnvAliases(input)
		assert.Equal(t, input, got)
	})

	t.Run("canonical wins", func(t *testing.T) {
		input := []string{"TINYAUTH_BASEPATH=/root", "TINYAUTH_BASE_PATH=/sso"}
		got := normalizeEnvAliases(input)
		assert.Equal(t, input, got)
	})

	t.Run("no base path", func(t *testing.T) {
		input := []string{"TINYAUTH_APPURL=https://example.com"}
		got := normalizeEnvAliases(input)
		assert.Equal(t, input, got)
	})
}