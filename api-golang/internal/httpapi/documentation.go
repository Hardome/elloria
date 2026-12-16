package httpapi

import (
	"encoding/json"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"

	swaggerfiles "github.com/swaggo/files/v2"
	"go.yaml.in/yaml/v3"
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
    url: "/documentation/json",
    dom_id: "#swagger-ui",
    presets: [SwaggerUIBundle.presets.apis, SwaggerUIStandalonePreset],
    layout: "StandaloneLayout",
    validatorUrl: null
  });
};`

type documentation struct {
	yaml []byte
	json []byte
}

func loadDocumentation(contractPath string) (*documentation, error) {
	source, err := os.ReadFile(contractPath)
	if err != nil {
		return nil, errors.New("не удалось прочитать OpenAPI")
	}
	var contract map[string]any
	if err := yaml.Unmarshal(source, &contract); err != nil {
		return nil, errors.New("некорректный OpenAPI")
	}
	data, err := json.Marshal(contract)
	if err != nil {
		return nil, errors.New("не удалось подготовить OpenAPI JSON")
	}
	return &documentation{yaml: source, json: data}, nil
}

func (docs *documentation) lookup(route string) http.HandlerFunc {
	const prefix = "/documentation/static/"
	switch route {
	case "/documentation", "/documentation/":
		return staticResponse("text/html; charset=utf-8", []byte(documentationHTML))
	case "/documentation/json":
		return staticResponse("application/json; charset=utf-8", docs.json)
	case "/documentation/yaml":
		return staticResponse("application/x-yaml", docs.yaml)
	case prefix + "swagger-initializer.js":
		return staticResponse("application/javascript; charset=utf-8", []byte(swaggerInitializer))
	case prefix + "index.html":
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "/documentation/")
			w.WriteHeader(http.StatusFound)
		}
	}
	name, ok := strings.CutPrefix(route, prefix)
	if !ok || name != path.Base(name) {
		return nil
	}
	file, err := fs.Stat(swaggerfiles.FS, name)
	if err != nil || file.IsDir() {
		return nil
	}
	return func(w http.ResponseWriter, req *http.Request) {
		data, err := fs.ReadFile(swaggerfiles.FS, name)
		if err != nil {
			notFound(w, req)
			return
		}
		writeBytes(w, 200, mime.TypeByExtension(path.Ext(name)), data)
	}
}

func staticResponse(contentType string, data []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		writeBytes(w, 200, contentType, data)
	}
}
