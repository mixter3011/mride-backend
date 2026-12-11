package contract

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

var httpMethods = map[string]bool{
	"GET":     true,
	"HEAD":    true,
	"POST":    true,
	"PUT":     true,
	"PATCH":   true,
	"DELETE":  true,
	"OPTIONS": true,
}

var ginParamRe = regexp.MustCompile(`:([A-Za-z0-9_]+)`)

func normalizeGinPath(p string) string {
	p = strings.ReplaceAll(p, "//", "/")
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	return ginParamRe.ReplaceAllString(p, `{$1}`)
}

func joinRoutePath(prefix, sub string) string {
	if prefix == "" || prefix == "/" {
		return normalizeGinPath(sub)
	}
	if sub == "" || sub == "/" {
		return normalizeGinPath(prefix)
	}
	return normalizeGinPath(strings.TrimRight(prefix, "/") + "/" + strings.TrimLeft(sub, "/"))
}

// extractRoutesFromFile inspects a Go source file for Gin route registrations
// (e.g. r.GET("/path", ...)) and group definitions (e.g. g := r.Group("/prefix", ...)),
// starting from initial receiver prefixes.
func extractRoutesFromFile(t *testing.T, filePath string, initialPrefixes map[string]string) map[string]bool {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filePath, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", filePath, err)
	}

	prefixes := make(map[string]string, len(initialPrefixes))
	for k, v := range initialPrefixes {
		prefixes[k] = v
	}

	routes := make(map[string]bool)

	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.AssignStmt:
			if len(node.Lhs) == 1 && len(node.Rhs) == 1 {
				lhsIdent, ok1 := node.Lhs[0].(*ast.Ident)
				call, ok2 := node.Rhs[0].(*ast.CallExpr)
				if ok1 && ok2 {
					if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Group" && len(call.Args) >= 1 {
						if recv, ok := sel.X.(*ast.Ident); ok {
							if base, tracked := prefixes[recv.Name]; tracked {
								if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
									if seg, err := strconv.Unquote(lit.Value); err == nil {
										prefixes[lhsIdent.Name] = joinRoutePath(base, seg)
									}
								}
							}
						}
					}
				}
			}
		case *ast.CallExpr:
			sel, ok := node.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			method := sel.Sel.Name
			if !httpMethods[method] || len(node.Args) < 1 {
				return true
			}
			recv, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			base, tracked := prefixes[recv.Name]
			if !tracked {
				return true
			}
			lit, ok := node.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			seg, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			full := joinRoutePath(base, seg)
			routes[method+" "+full] = true
		}
		return true
	})

	return routes
}

func collectRouterRoutes(t *testing.T, repoRoot string) map[string]bool {
	t.Helper()
	files := []struct {
		rel      string
		prefixes map[string]string
	}{
		{"cmd/server/main.go", map[string]string{"r": "/"}},
		{"internal/handlers/health.go", map[string]string{"router": "/"}},
		{"internal/handlers/password_recovery.go", map[string]string{"router": "/"}},
		{"internal/handlers/driver_admin.go", map[string]string{"protected": "/"}},
		{"internal/handlers/avatar_uploads.go", map[string]string{"protected": "/"}},
		{"internal/handlers/saved_places.go", map[string]string{"protected": "/"}},
	}

	all := make(map[string]bool)
	for _, f := range files {
		got := extractRoutesFromFile(t, filepath.Join(repoRoot, f.rel), f.prefixes)
		if len(got) == 0 {
			t.Fatalf("expected routes in %s, found none", f.rel)
		}
		for k := range got {
			all[k] = true
		}
	}
	return all
}

type openAPIDoc struct {
	OpenAPI        string                 `yaml:"openapi"`
	Paths          map[string]any         `yaml:"paths"`
	Components     map[string]any         `yaml:"components"`
	XMissingRoutes *openAPIMissingSection `yaml:"x-missing-routes"`
}

type openAPIMissingSection struct {
	Routes []struct {
		Route  string `yaml:"route"`
		Status string `yaml:"status"`
	} `yaml:"routes"`
}

func resolvePointer(root map[string]any, ref string) (any, bool) {
	if !strings.HasPrefix(ref, "#/") {
		return nil, false
	}
	parts := strings.Split(strings.TrimPrefix(ref, "#/"), "/")
	var cur any = root
	for _, part := range parts {
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		next, exists := m[part]
		if !exists {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

func verifyAllRefs(t *testing.T, root map[string]any, node any) {
	t.Helper()
	switch v := node.(type) {
	case map[string]any:
		if ref, ok := v["$ref"].(string); ok {
			if _, found := resolvePointer(root, ref); !found {
				t.Errorf("unresolved $ref in openapi.yaml: %s", ref)
			}
		}
		for _, child := range v {
			verifyAllRefs(t, root, child)
		}
	case []any:
		for _, child := range v {
			verifyAllRefs(t, root, child)
		}
	}
}

func TestOpenAPIMatchesRouterRoutes(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	routerRoutes := collectRouterRoutes(t, repoRoot)

	raw, err := os.ReadFile(filepath.Join(repoRoot, "openapi.yaml"))
	if err != nil {
		t.Fatalf("read openapi.yaml: %v", err)
	}

	var doc openAPIDoc
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse openapi.yaml: %v", err)
	}
	if !strings.HasPrefix(doc.OpenAPI, "3.0.") {
		t.Fatalf("unexpected openapi version: %q", doc.OpenAPI)
	}

	var rawMap map[string]any
	if err := yaml.Unmarshal(raw, &rawMap); err != nil {
		t.Fatalf("parse openapi.yaml map: %v", err)
	}
	verifyAllRefs(t, rawMap, rawMap)

	specRoutes := make(map[string]bool)
	for path, item := range doc.Paths {
		pathObj, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("path %s is not a YAML mapping", path)
		}
		if ref, ok := pathObj["$ref"].(string); ok {
			target, found := resolvePointer(rawMap, ref)
			if !found {
				t.Fatalf("path %s $ref %s not found", path, ref)
			}
			pathObj, ok = target.(map[string]any)
			if !ok {
				t.Fatalf("path %s $ref %s did not resolve to mapping", path, ref)
			}
		}
		for k := range pathObj {
			method := strings.ToUpper(k)
			if httpMethods[method] {
				specRoutes[method+" "+path] = true
			}
		}
	}

	// Intentionally undocumented routes (empty: every registered route is documented).
	intentionallyUndocumented := map[string]bool{}

	var missingInSpec []string
	for route := range routerRoutes {
		if !specRoutes[route] && !intentionallyUndocumented[route] {
			missingInSpec = append(missingInSpec, route)
		}
	}
	sort.Strings(missingInSpec)
	if len(missingInSpec) > 0 {
		t.Errorf("routes registered in router but missing from openapi.yaml (%d):\n  %s",
			len(missingInSpec), strings.Join(missingInSpec, "\n  "))
	}

	var extraInSpec []string
	for route := range specRoutes {
		if !routerRoutes[route] {
			extraInSpec = append(extraInSpec, route)
		}
	}
	sort.Strings(extraInSpec)
	if len(extraInSpec) > 0 {
		t.Errorf("routes documented in openapi.yaml but not registered in router (%d):\n  %s",
			len(extraInSpec), strings.Join(extraInSpec, "\n  "))
	}

	if doc.XMissingRoutes == nil || len(doc.XMissingRoutes.Routes) == 0 {
		t.Fatalf("expected explicit x-missing-routes list in openapi.yaml")
	}
	for _, m := range doc.XMissingRoutes.Routes {
		if m.Status != "missing" {
			t.Errorf("x-missing-routes entry %q has status %q, want \"missing\"", m.Route, m.Status)
		}
		if routerRoutes[m.Route] {
			t.Errorf("route %q is listed in x-missing-routes but is actually registered in router", m.Route)
		}
	}
}
