package api

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/pb33f/libopenapi"
	"github.com/pb33f/libopenapi/datamodel"

	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/version"
)

// parseOpenAPI parses an OpenAPI document. Schemas may contain arrays of
// themselves, such as SPFNode: an empty array ends the recursion. Errors are
// returned rather than logged.
func parseOpenAPI(t *testing.T, spec []byte) libopenapi.Document {
	t.Helper()
	doc, err := libopenapi.NewDocumentWithConfiguration(spec, &datamodel.DocumentConfiguration{
		IgnoreArrayCircularReferences: true,
		Logger:                        slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestOpenAPIEndpoint(t *testing.T) {
	old := version.Version
	version.Version = "v1.2.3"
	t.Cleanup(func() { version.Version = old })
	s := New(&config.Config{}, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/openapi.yaml", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/yaml" {
		t.Fatalf("GET /api/v1/openapi.yaml: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	model, err := parseOpenAPI(t, rec.Body.Bytes()).BuildV3Model()
	if err != nil {
		t.Fatal(err)
	}
	if v := model.Model.Info.Version; v != "v1.2.3" {
		t.Errorf("info.version = %q, want the server's version", v)
	}
}
