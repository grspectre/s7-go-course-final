package http

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"

	"s7-go-course-final/services/gateway/api"
)

// swaggerFS встраивает статические файлы Swagger UI (JS, CSS) прямо в бинарник,
// благодаря чему документация не зависит от внешних CDN (Cloudflare, cdnjs) и
// работает полностью автономно (offline/airgap/РКН-safe).
//
//go:embed static/swagger/*
var swaggerFS embed.FS

// swaggerHTML — шаблон страницы Swagger UI, загружающий ресурсы локально с сервера.
const swaggerHTML = `<!DOCTYPE html>
<html lang="ru">
<head>
  <meta charset="UTF-8">
  <title>Swagger UI — Система аналитики личных трат</title>
  <link rel="stylesheet" href="/swagger/static/swagger-ui.css" />
  <style>
    html { box-sizing: border-box; overflow: -moz-scrollbars-vertical; overflow-y: scroll; }
    *, *:before, *:after { box-sizing: inherit; }
    body { margin: 0; background: #fafafa; }
    .topbar { display: none; }
  </style>
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="/swagger/static/swagger-ui-bundle.js"></script>
  <script src="/swagger/static/swagger-ui-standalone-preset.js"></script>
  <script>
    window.onload = function() {
      window.ui = SwaggerUIBundle({
        url: "/openapi.yaml",
        dom_id: '#swagger-ui',
        deepLinking: true,
        presets: [
          SwaggerUIBundle.presets.apis,
          SwaggerUIStandalonePreset
        ],
        layout: "BaseLayout"
      });
    };
  </script>
</body>
</html>
`

// openapiHandler отдаёт файл спецификации в YAML.
func (a *API) openapiHandler(w http.ResponseWriter, _ *http.Request) {
	writeRaw(w, http.StatusOK, "application/yaml; charset=utf-8", api.OpenAPISpec)
}

// swaggerUIHandler отдаёт страницу интерактивной документации Swagger UI или её статику.
func (a *API) swaggerUIHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/swagger" {
		http.Redirect(w, r, "/swagger/", http.StatusMovedPermanently)
		return
	}

	// Раздача встроенных локальных статических файлов (JS, CSS).
	if strings.HasPrefix(r.URL.Path, "/swagger/static/") {
		sub, err := fs.Sub(swaggerFS, "static/swagger")
		if err != nil {
			a.notFound(w, r)
			return
		}
		http.StripPrefix("/swagger/static/", http.FileServer(http.FS(sub))).ServeHTTP(w, r)
		return
	}

	if r.URL.Path != "/swagger/" {
		a.notFound(w, r)
		return
	}
	writeRaw(w, http.StatusOK, "text/html; charset=utf-8", []byte(swaggerHTML))
}
