package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tinyauthapp/tinyauth/internal/model"
	"github.com/tinyauthapp/tinyauth/internal/utils/logger"
)

func newTestUI(t *testing.T, basePath string) (*UIMiddleware, *gin.Engine) {
	t.Helper()

	log := logger.NewLogger().WithTestConfig()
	log.Init()

	ui := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<html><head><title>x</title></head><body></body></html>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log('ok');")},
	}

	m, err := newUIMiddleware(ui, &model.RuntimeConfig{BasePath: basePath}, log)
	require.NoError(t, err)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(m.Middleware())
	router.NoRoute(func(c *gin.Context) {
		c.Status(http.StatusNotFound)
	})

	return m, router
}

func TestInjectRuntimeConfig(t *testing.T) {
	injected, ok := injectRuntimeConfig([]byte("<html><head></head><body></body></html>"), "/sso")
	require.True(t, ok)
	assert.Contains(t, string(injected), `<base href="/sso/">`)
	assert.Contains(t, string(injected), `window.__TINYAUTH_BASE_PATH__ = "/sso";`)

	injected, ok = injectRuntimeConfig([]byte("<html><head></head><body></body></html>"), "")
	require.True(t, ok)
	assert.Contains(t, string(injected), `<base href="/">`)
	assert.Contains(t, string(injected), `window.__TINYAUTH_BASE_PATH__ = "";`)

	original := []byte("no head here")
	injected, ok = injectRuntimeConfig(original, "/sso")
	assert.False(t, ok)
	assert.Equal(t, original, injected)
}

func TestUIMiddlewareServesInjectedIndex(t *testing.T) {
	_, router := newTestUI(t, "/sso")

	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `<base href="/sso/">`)
	assert.Contains(t, rec.Body.String(), `window.__TINYAUTH_BASE_PATH__ = "/sso";`)
}

func TestUIMiddlewareInjectsBaseForNestedRoute(t *testing.T) {
	_, router := newTestUI(t, "/sso")

	req := httptest.NewRequest(http.MethodGet, "/oidc/authorize", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `<base href="/sso/">`)
}

func TestUIMiddlewareRootBasePath(t *testing.T) {
	_, router := newTestUI(t, "")

	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `<base href="/">`)
	assert.Contains(t, rec.Body.String(), `window.__TINYAUTH_BASE_PATH__ = "";`)
}

func TestUIMiddlewareServesAssets(t *testing.T) {
	_, router := newTestUI(t, "/sso")

	req := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "console.log('ok');", rec.Body.String())
	assert.Contains(t, rec.Header().Get("Cache-Control"), "max-age=2592000")
}