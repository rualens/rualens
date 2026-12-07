package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/pb33f/jsonschema/v6"
	"github.com/pb33f/libopenapi"
	"github.com/pb33f/libopenapi-validator/schema_validation"
	"github.com/pb33f/libopenapi/datamodel"
	v3 "github.com/pb33f/libopenapi/datamodel/high/v3"

	"github.com/rualens/rualens/core/internal/auth"
	"github.com/rualens/rualens/core/internal/config"
	"github.com/rualens/rualens/core/internal/tokens"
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

// TestOpenAPIValid validates openapi.yaml against the OpenAPI 3.1 schema, and
// its schemas against JSON Schema 2020-12, which the OpenAPI schema does not
// check.
func TestOpenAPIValid(t *testing.T) {
	doc := parseOpenAPI(t, openAPISpec)
	if ok, errs := schema_validation.ValidateOpenAPIDocument(doc); !ok {
		for _, e := range errs {
			t.Errorf("%s", e.Message)
			for _, v := range e.SchemaValidationErrors {
				t.Errorf("  line %d, %s: %s", v.Line, v.FieldPath, v.Reason)
			}
		}
	}
	openAPIModel(t)

	// Gather the component schemas and every inline one in $defs, with
	// references to components rewritten, and compile the result: the
	// compiler validates it against the JSON Schema metaschema.
	spec := *doc.GetSpecInfo().GetSpecJSON()
	defs := map[string]any{}
	if components, ok := spec["components"].(map[string]any); ok {
		if schemas, ok := components["schemas"].(map[string]any); ok {
			maps.Copy(defs, schemas)
		}
	}
	var gather func(path string, v any)
	gather = func(path string, v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, child := range v {
				if k == "schema" {
					defs[path] = child
				}
				gather(path+"/"+k, child)
			}
		case []any:
			for i, child := range v {
				gather(path+"/"+strconv.Itoa(i), child)
			}
		}
	}
	gather("paths", spec["paths"])
	if components, ok := spec["components"].(map[string]any); ok {
		gather("parameters", components["parameters"])
		gather("responses", components["responses"])
	}
	b, err := json.Marshal(map[string]any{"$schema": "https://json-schema.org/draft/2020-12/schema", "$defs": defs})
	if err != nil {
		t.Fatal(err)
	}
	b = bytes.ReplaceAll(b, []byte(`"#/components/schemas/`), []byte(`"#/$defs/`))
	schemas, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("openapi-schemas.json", schemas); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Compile("openapi-schemas.json"); err != nil {
		t.Errorf("invalid schemas: %v", err)
	}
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

// access is who may call a route, as its middlewares decide.
type access struct {
	// authenticated is set behind the authentication middleware.
	authenticated bool
	// minRole is the lowest role of a user that passes, 0 when none does.
	minRole role
	// tokens is set when an API token with some role passes.
	tokens bool
	// instanceAdmin is set when only instance administrators pass.
	instanceAdmin bool
}

// routeAccess runs the authorization middlewares of a route, requireUser and
// requireRole, for users and API tokens of each role. The others are skipped:
// they need a database, and do not decide who may call the route.
func routeAccess(r walkedRoute) access {
	funcPtr := func(f any) uintptr { return reflect.ValueOf(f).Pointer() }
	// The closures requireRole returns are recognized by name: one made here
	// would be another function wherever the compiler inlines requireRole.
	const roleCheck = ".requireRole."
	var a access
	var checks []func(http.Handler) http.Handler
	for _, mw := range r.middlewares {
		p := funcPtr(mw)
		switch {
		case p == funcPtr(passThrough):
			a.authenticated = true
		case p == funcPtr(requireUser), strings.Contains(runtime.FuncForPC(p).Name(), roleCheck):
			checks = append(checks, mw)
		case strings.HasSuffix(runtime.FuncForPC(p).Name(), ".instanceAccess-fm"):
			// It needs the database; its own tests cover who passes.
			a.instanceAdmin = true
		}
	}
	passes := func(ctx context.Context, rl role) bool {
		ctx = context.WithValue(ctx, orgCtxKey{}, orgAccess{Role: rl})
		reached := false
		var h http.Handler = http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })
		for _, mw := range slices.Backward(checks) {
			h = mw(h)
		}
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil))
		return reached
	}
	for _, rl := range []role{roleOwner, roleAdmin, roleViewer} {
		if passes(auth.WithUser(context.Background(), &auth.User{}), rl) {
			a.minRole = rl
		}
	}
	for _, rl := range []role{roleViewer, roleAdmin} {
		ctx := context.WithValue(context.Background(), tokenCtxKey{}, &tokens.Token{Role: roleName(rl)})
		if passes(ctx, rl) {
			a.tokens = true
		}
	}
	return a
}

// TestOpenAPIRoles checks the access the specification documents for each
// operation against its middlewares: public operations have no security
// requirement, operations API tokens cannot call list only the oidc scheme,
// and organization-scoped operations give their minimum role in
// x-rualens-min-role.
func TestOpenAPIRoles(t *testing.T) {
	model, ops := openAPIOperations(t)
	routes := walkRoutes(t)
	for key, op := range ops {
		r, ok := routes[key]
		if !ok {
			continue // reported by TestOpenAPIRoutes
		}
		a := routeAccess(r)

		security := op.Security
		if security == nil {
			security = model.Security
		}
		var schemes []string
		for _, req := range security {
			for name := range req.Requirements.KeysFromOldest() {
				schemes = append(schemes, name)
			}
		}
		slices.Sort(schemes)
		want := []string{"apiToken", "oidc"}
		switch {
		case !a.authenticated:
			want = nil
		case !a.tokens:
			want = []string{"oidc"}
		}
		if !slices.Equal(schemes, want) {
			t.Errorf("%s: security schemes %v, want %v", key, schemes, want)
		}

		var minRole string
		if op.Extensions != nil {
			if n := op.Extensions.GetOrZero("x-rualens-min-role"); n != nil {
				minRole = n.Value
			}
		}
		wantRole := ""
		if strings.HasPrefix(key[strings.Index(key, " ")+1:], "/api/v1/orgs/{orgID}") {
			wantRole = roleName(a.minRole)
		}
		if minRole != wantRole {
			t.Errorf("%s: x-rualens-min-role %q, want %q", key, minRole, wantRole)
		}

		instanceAdmin := false
		if op.Extensions != nil {
			if n := op.Extensions.GetOrZero("x-rualens-instance-admin"); n != nil {
				instanceAdmin = n.Value == "true"
			}
		}
		if instanceAdmin != a.instanceAdmin {
			t.Errorf("%s: x-rualens-instance-admin %v, want %v", key, instanceAdmin, a.instanceAdmin)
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
