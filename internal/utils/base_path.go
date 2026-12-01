package utils

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var basePathPattern = regexp.MustCompile(`^[A-Za-z0-9._~/-]+$`)

func NormalizeBasePath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "/" {
		return "", nil
	}

	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}

	raw = strings.TrimRight(raw, "/")
	if raw == "" {
		return "", nil
	}

	if strings.Contains(raw, "..") || strings.Contains(raw, "//") {
		return "", fmt.Errorf("invalid base path %q: must not contain '..' or '//'", raw)
	}

	if strings.ContainsAny(raw, "?#\\") {
		return "", fmt.Errorf("invalid base path %q: must not contain query, fragment or backslash", raw)
	}

	if !basePathPattern.MatchString(raw) {
		return "", fmt.Errorf("invalid base path %q: contains unsupported characters", raw)
	}

	return raw, nil
}

func ComposeAppURL(origin, basePath string) string {
	if basePath == "" {
		return origin
	}
	return strings.TrimRight(origin, "/") + basePath
}

func ResolveAppURL(rawAppURL, rawBasePath string) (string, string, error) {
	parsed, err := url.Parse(rawAppURL)
	if err != nil {
		return "", "", fmt.Errorf("failed to parse app url: %w", err)
	}

	if parsed.Path != "" && parsed.Path != "/" {
		return "", "", fmt.Errorf("app url must not contain a path; use TINYAUTH_BASE_PATH instead")
	}

	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", "", fmt.Errorf("app url must not contain query or fragment")
	}

	origin, err := SafeParseAppURL(rawAppURL)
	if err != nil {
		return "", "", fmt.Errorf("failed to parse app url: %w", err)
	}

	basePath, err := NormalizeBasePath(rawBasePath)
	if err != nil {
		return "", "", err
	}

	return ComposeAppURL(origin, basePath), basePath, nil
}