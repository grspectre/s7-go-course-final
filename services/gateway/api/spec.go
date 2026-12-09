package api

import _ "embed"

// OpenAPISpec содержит встроенный файл openapi.yaml.
//
//go:embed openapi.yaml
var OpenAPISpec []byte
