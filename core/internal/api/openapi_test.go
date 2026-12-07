package api

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/pb33f/libopenapi"
	"github.com/pb33f/libopenapi/datamodel"
	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"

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

// openAPIModel parses openapi.yaml, failing the test on any error, such as a
// reference that does not resolve.
func openAPIModel(t *testing.T) *v3.Document {
	t.Helper()
	model, err := parseOpenAPI(t, openAPISpec).BuildV3Model()
	if err != nil {
		t.Fatal(err)
	}
	return &model.Model
}

// openAPIOperations returns the operations of the specification by
// "METHOD /path".
func openAPIOperations(t *testing.T) (*v3.Document, map[string]*v3.Operation) {
	t.Helper()
	model := openAPIModel(t)
	ops := map[string]*v3.Operation{}
	for path, item := range model.Paths.PathItems.FromOldest() {
		for method, op := range item.GetOperations().FromOldest() {
			ops[strings.ToUpper(method)+" "+path] = op
		}
	}
	return model, ops
}

// walkedRoute is a route of the router and the middlewares that run before
// its handler.
type walkedRoute struct {
	key         string
	middlewares []func(http.Handler) http.Handler
}

// passThrough stands for the authentication middleware, so routes behind it
// can be told apart.
func passThrough(next http.Handler) http.Handler { return next }

// walkRoutes returns the routes of the router by "METHOD /path", with the
// trailing slash of a subrouter's root route removed.
func walkRoutes(t *testing.T) map[string]walkedRoute {
	t.Helper()
	s := New(&config.Config{}, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	routes := map[string]walkedRoute{}
	err := chi.Walk(s.routes(passThrough).(chi.Routes),
		func(method, route string, _ http.Handler, mws ...func(http.Handler) http.Handler) error {
			if len(route) > 1 {
				route = strings.TrimSuffix(route, "/")
			}
			key := method + " " + route
			routes[key] = walkedRoute{key: key, middlewares: mws}
			return nil
		})
	if err != nil {
		t.Fatal(err)
	}
	return routes
}

func TestOpenAPIRoutes(t *testing.T) {
	_, ops := openAPIOperations(t)
	routes := walkRoutes(t)
	for key := range routes {
		if ops[key] == nil {
			t.Errorf("%s is missing from openapi.yaml", key)
		}
	}
	for key := range ops {
		if _, ok := routes[key]; !ok {
			t.Errorf("openapi.yaml lists %s, which is not a route", key)
		}
	}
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
