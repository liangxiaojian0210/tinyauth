package loaders

import (
	"fmt"
	"os"
	"strings"

	"github.com/tinyauthapp/paerser/cli"
	"github.com/tinyauthapp/paerser/env"
	"github.com/tinyauthapp/tinyauth/internal/model"
)

const (
	basePathAlias     = "TINYAUTH_BASE_PATH"
	basePathCanonical = "TINYAUTH_BASEPATH"
)

type EnvLoader struct{}

func normalizeEnvAliases(environ []string) []string {
	canonicalSet := false
	aliasSet := false
	aliasValue := ""

	for _, entry := range environ {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}

		switch strings.ToUpper(key) {
		case basePathCanonical:
			canonicalSet = true
		case basePathAlias:
			aliasSet = true
			aliasValue = value
		}
	}

	if canonicalSet || !aliasSet {
		return environ
	}

	return append(environ, basePathCanonical+"="+aliasValue)
}

func (e *EnvLoader) Load(_ []string, cmd *cli.Command) (bool, error) {
	vars := env.FindPrefixedEnvVars(normalizeEnvAliases(os.Environ()), model.DefaultNamePrefix, cmd.Configuration)
	if len(vars) == 0 {
		return false, nil
	}

	if err := env.Decode(vars, model.DefaultNamePrefix, cmd.Configuration); err != nil {
		return false, fmt.Errorf("failed to decode configuration from environment variables: %w", err)
	}

	return true, nil
}
