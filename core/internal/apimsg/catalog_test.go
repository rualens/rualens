package apimsg

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// message is a message of the API found in the code.
type message struct {
	key, text, at string
}

// messages finds the messages in the code under dir: the calls of
// apimsg.New and of the API's helpers that build one, and the apiError
// literals that set a key.
func messages(t *testing.T, dir string) []message {
	t.Helper()
	var out []message
	fset := token.NewFileSet()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		str := func(e ast.Expr) (string, bool) {
			lit, ok := e.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return "", false
			}
			s, err := strconv.Unquote(lit.Value)
			return s, err == nil
		}
		add := func(n ast.Node, keyExpr, textExpr ast.Expr) {
			key, ok1 := str(keyExpr)
			text, ok2 := str(textExpr)
			if !ok1 || !ok2 {
				t.Errorf("%s: the key and text of a message must be literals", fset.Position(n.Pos()))
				return
			}
			out = append(out, message{key, text, fset.Position(n.Pos()).String()})
		}
		// The helpers themselves pass their arguments on.
		helpers := []string{"invalid", "conflict", "coded", "msgError", "invalidErr", "InvalidMsg", "With"}
		for _, decl := range f.Decls {
			if fd, ok := decl.(*ast.FuncDecl); ok && slices.Contains(helpers, fd.Name.Name) {
				continue
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CallExpr:
					var name string
					switch fn := n.Fun.(type) {
					case *ast.Ident:
						name = f.Name.Name + "." + fn.Name
					case *ast.SelectorExpr:
						if x, ok := fn.X.(*ast.Ident); ok {
							name = x.Name + "." + fn.Sel.Name
						}
					}
					switch name {
					case "apimsg.New", "api.invalid", "api.conflict", "instance.InvalidMsg":
						if len(n.Args) >= 2 {
							add(n, n.Args[0], n.Args[1])
						}
					case "api.coded":
						if len(n.Args) >= 3 {
							add(n, n.Args[1], n.Args[2])
						}
					}
				case *ast.CompositeLit:
					if id, ok := n.Type.(*ast.Ident); !ok || id.Name != "apiError" {
						return true
					}
					var key, text ast.Expr
					for _, e := range n.Elts {
						kv, ok := e.(*ast.KeyValueExpr)
						if !ok {
							continue
						}
						switch kv.Key.(*ast.Ident).Name {
						case "Key":
							key = kv.Value
						case "Message":
							text = kv.Value
						}
					}
					if key != nil {
						add(n, key, text)
					}
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// catalog returns the apiError messages of a catalog of the UI.
func catalog(t *testing.T, lang string) map[string]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "ui", "src", "locales", lang+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var c struct {
		APIError map[string]string `json:"apiError"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatalf("%s.json: %v", lang, err)
	}
	return c.APIError
}

var (
	placeholder = regexp.MustCompile(`\{(\w+)\}`)
	// argument matches the arguments of an ICU message, plurals included.
	argument = regexp.MustCompile(`\{\s*(\w+)`)
)

// TestCatalog checks that the UI translates every message of the API: each
// key is in the English and Italian catalogs, under apiError, with the
// placeholders of the English text, and the catalogs have no other key.
func TestCatalog(t *testing.T) {
	msgs := messages(t, filepath.Join("..", ".."))
	if len(msgs) < 50 {
		t.Fatalf("found %d messages: the search is broken", len(msgs))
	}
	texts := map[string]message{}
	for _, m := range msgs {
		if !regexp.MustCompile(`^[a-z][a-z0-9_]*$`).MatchString(m.key) {
			t.Errorf("%s: key %q is not snake_case", m.at, m.key)
		}
		if prev, ok := texts[m.key]; ok && prev.text != m.text {
			t.Errorf("%s: key %q has another text at %s", m.at, m.key, prev.at)
		}
		texts[m.key] = m
	}
	for _, lang := range []string{"en", "it"} {
		c := catalog(t, lang)
		for key, m := range texts {
			tr, ok := c[key]
			if !ok {
				t.Errorf("%s.json: apiError.%s is missing (%s: %q)", lang, key, m.at, m.text)
				continue
			}
			var args []string
			for _, a := range argument.FindAllStringSubmatch(tr, -1) {
				args = append(args, a[1])
			}
			for _, p := range placeholder.FindAllStringSubmatch(m.text, -1) {
				if !slices.Contains(args, p[1]) {
					t.Errorf("%s.json: apiError.%s does not use {%s}", lang, key, p[1])
				}
			}
		}
		for key := range c {
			if _, ok := texts[key]; !ok {
				t.Errorf("%s.json: apiError.%s is not a message of the API", lang, key)
			}
		}
	}
}
