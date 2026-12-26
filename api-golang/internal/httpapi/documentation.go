package httpapi

import (
	"errors"
	"net/http"
	"os"

	swaggerfiles "github.com/swaggo/files/v2"
)

const documentationHTML = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>ELLORIA API · Swagger UI</title>
  <link rel="icon" href="/documentation/static/favicon-32x32.png">
  <link rel="stylesheet" href="/documentation/static/swagger-ui.css">
  <link rel="stylesheet" href="/documentation/static/index.css">
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="/documentation/static/swagger-ui-bundle.js"></script>
  <script src="/documentation/static/swagger-ui-standalone-preset.js"></script>
  <script src="/documentation/static/swagger-initializer.js"></script>
</body>
</html>`

const swaggerInitializer = `window.onload = () => {
  window.ui = SwaggerUIBundle({
    url: "/documentation/yaml",
    dom_id: "#swagger-ui",
    presets: [SwaggerUIBundle.presets.apis, SwaggerUIStandalonePreset],
    layout: "StandaloneLayout",
    validatorUrl: null
  });
};`

func (server *Handler) registerDocumentation(contractPath string) error {
	contract, err := os.ReadFile(contractPath)

	if err != nil {
		return errors.New("не удалось прочитать OpenAPI")
	}

	index := server.limited(staticResponse("text/html; charset=utf-8", []byte(documentationHTML)))
	server.mux.HandleFunc("GET /documentation", index)
	server.mux.HandleFunc("GET /documentation/{$}", index)
	server.mux.HandleFunc("GET /documentation/yaml", server.limited(staticResponse("application/yaml", contract)))

	const prefix = "/documentation/static/"
	files := http.StripPrefix(prefix, http.FileServerFS(swaggerfiles.FS))
	server.mux.HandleFunc("GET "+prefix+"{file}", server.limited(files.ServeHTTP))

	initializer := staticResponse("text/javascript; charset=utf-8", []byte(swaggerInitializer))
	server.mux.HandleFunc("GET "+prefix+"swagger-initializer.js", server.limited(initializer))

	return nil
}

func staticResponse(contentType string, data []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		writeBytes(w, http.StatusOK, contentType, data)
	}
}
