package api

import (
	"bytes"
	_ "embed"
	"net/http"

	"github.com/rualens/rualens/core/internal/version"
)

// openAPISpec is the OpenAPI description of the API. TestOpenAPIRoutes checks
// that it lists every route, and TestOpenAPIRoles the access of each.
//
//go:embed openapi.yaml
var openAPISpec []byte

// openAPIVersion is the placeholder of info.version in openapi.yaml.
const openAPIVersion = "version: 0.0.0-dev\n"

// openAPIDocument returns the OpenAPI description with the server's version.
func openAPIDocument() []byte {
	return bytes.Replace(openAPISpec, []byte(openAPIVersion), []byte("version: '"+version.Version+"'\n"), 1)
}

func (s *Server) openAPI(w http.ResponseWriter, _ *http.Request) error {
	w.Header().Set("Content-Type", "application/yaml")
	_, err := w.Write(openAPIDocument())
	return err
}
