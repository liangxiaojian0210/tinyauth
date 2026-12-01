package middleware

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/tinyauthapp/tinyauth/internal/assets"
	"github.com/tinyauthapp/tinyauth/internal/model"
	"github.com/tinyauthapp/tinyauth/internal/utils/logger"
	"go.uber.org/dig"

	"github.com/gin-gonic/gin"
)

type UIMiddleware struct {
	uiFs         fs.FS
	uiFileServer http.Handler
	indexHTML    []byte
}

type UIMiddlewareInput struct {
	dig.In

	Log           *logger.Logger
	RuntimeConfig *model.RuntimeConfig
}

func NewUIMiddleware(i UIMiddlewareInput) (*UIMiddleware, error) {
	ui, err := fs.Sub(assets.FrontendAssets, "dist")

	if err != nil {
		return nil, fmt.Errorf("failed to load ui assets: %w", err)
	}

	return newUIMiddleware(ui, i.RuntimeConfig, i.Log)
}

func newUIMiddleware(ui fs.FS, runtime *model.RuntimeConfig, log *logger.Logger) (*UIMiddleware, error) {
	indexHTML, err := fs.ReadFile(ui, "index.html")

	if err != nil {
		return nil, fmt.Errorf("failed to read index.html: %w", err)
	}

	basePath := ""
	if runtime != nil {
		basePath = runtime.BasePath
	}

	injected, ok := injectRuntimeConfig(indexHTML, basePath)
	if !ok && log != nil {
		log.App.Warn().Msg("index.html has no <head>; runtime base path was not injected")
	}

	return &UIMiddleware{
		uiFs:         ui,
		uiFileServer: http.FileServerFS(ui),
		indexHTML:    injected,
	}, nil
}

func injectRuntimeConfig(indexHTML []byte, basePath string) ([]byte, bool) {
	baseHref := "/"
	if basePath != "" {
		baseHref = basePath + "/"
	}

	basePathJSON, err := json.Marshal(basePath)
	if err != nil {
		return indexHTML, false
	}

	snippet := fmt.Sprintf(
		"<base href=%q>\n<script>window.__TINYAUTH_BASE_PATH__ = %s;</script>\n",
		baseHref, basePathJSON,
	)

	html := string(indexHTML)
	if !strings.Contains(html, "<head>") {
		return indexHTML, false
	}

	return []byte(strings.Replace(html, "<head>", "<head>\n"+snippet, 1)), true
}

func (m *UIMiddleware) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		path := strings.TrimPrefix(c.Request.URL.Path, "/")

		switch strings.SplitN(path, "/", 2)[0] {
		case "api", "resources", ".well-known", "authorize":
			c.Next()
			return
		case "robots.txt":
			c.Writer.Header().Set("Content-Type", "text/plain")
			c.Writer.WriteHeader(http.StatusOK)
			c.Writer.Write([]byte("User-agent: *\nDisallow: /\n"))
			return
		default:
			if path == "" || path == "index.html" {
				m.serveIndex(c)
				return
			}

			_, err := fs.Stat(m.uiFs, path)

			maxAge := 15 * time.Minute

			if os.IsNotExist(err) {
				m.serveIndex(c)
				return
			}

			if strings.HasPrefix(path, "assets/") {
				maxAge = 30 * 24 * time.Hour
			}

			c.Writer.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", int(maxAge.Seconds())))
			m.uiFileServer.ServeHTTP(c.Writer, c.Request)
			c.Abort()
			return
		}
	}
}

func (m *UIMiddleware) serveIndex(c *gin.Context) {
	c.Writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	c.Writer.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", int((15 * time.Minute).Seconds())))
	c.Writer.WriteHeader(http.StatusOK)
	_, _ = c.Writer.Write(m.indexHTML)
	c.Abort()
}