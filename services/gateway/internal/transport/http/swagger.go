package http

import (
	"net/http"
	"strings"

	"s7-go-course-final/services/gateway/api"
)

// swaggerHTML — шаблон страницы Swagger UI на базе cdnjs.
// Использует стандартную статическую библиотеку swagger-ui-dist.
const swaggerHTML = `<!DOCTYPE html>
<html lang="ru">
<head>
  <meta charset="UTF-8">
  <title>Swagger UI — Система аналитики личных трат</title>
  <link rel="stylesheet" href="https://cdnjs.cloudflare.com/ajax/libs/swagger-ui/5.18.2/swagger-ui.min.css" />
  <style>
    html { box-sizing: border-box; overflow: -moz-scrollbars-vertical; overflow-y: scroll; }
    *, *:before, *:after { box-sizing: inherit; }
    body { margin: 0; background: #fafafa; }
    .topbar { display: none; }
  </style>
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://cdnjs.cloudflare.com/ajax/libs/swagger-ui/5.18.2/swagger-ui-bundle.min.js"></script>
  <script src="https://cdnjs.cloudflare.com/ajax/libs/swagger-ui/5.18.2/swagger-ui-standalone-preset.min.js"></script>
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

// swaggerUIHandler отдаёт страницу интерактивной документации Swagger UI.
func (a *API) swaggerUIHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/swagger" {
		http.Redirect(w, r, "/swagger/", http.StatusMovedPermanently)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/swagger/") && r.URL.Path != "/swagger/" {
		a.notFound(w, r)
		return
	}
	writeRaw(w, http.StatusOK, "text/html; charset=utf-8", []byte(swaggerHTML))
}
