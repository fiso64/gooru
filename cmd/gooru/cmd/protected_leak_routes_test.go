package cmd

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// notInLeakTest are the routes the leak test does not use, and why that is all
// right. A new route has to be used there or explained here.
var notInLeakTest = map[string]string{
	"/": "serves the web interface, which has nothing of the library",

	"/api/v1/auth/login":           "accounts are only in the database",
	"/api/v1/auth/logout":          "accounts are only in the database",
	"/api/v1/auth/me":              "accounts are only in the database",
	"/api/v1/auth/change-password": "accounts are only in the database",
	"/api/v1/saved-searches":       "needs an account; only in the database",
	"/api/v1/saved-searches/":      "needs an account; only in the database",
	"/api/v1/ui-state":             "needs an account; only in the database",
	"/api/v1/ui-state/":            "needs an account; only in the database",

	"/api/v1/settings": "settings are only in the database",

	"/api/v1/url-imports":  "needs another server; TestURLImport covers it encrypted",
	"/api/v1/url-imports/": "needs another server; TestURLImport covers it encrypted",

	"/api/v1/maintenance-jobs/":     "its jobs only write to the database",
	"/api/v1/operations/cancel-all": "stops work that the test wants to finish",
	"/api/v1/operations/events":     "never ends; sends what /api/v1/operations does",
}

type routeCoverage struct {
	mux      *http.ServeMux
	patterns []string
	used     map[string]bool
}

// newRouteCoverage reads the routes from the source, where they are all
// registered in one place, so that none can be forgotten.
func newRouteCoverage(t *testing.T) *routeCoverage {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "../../../internal/serve/server.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	c := &routeCoverage{mux: http.NewServeMux(), used: map[string]bool{}}
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || len(call.Args) != 2 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "Handle" && sel.Sel.Name != "HandleFunc") {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok {
			t.Error("a route is not registered under a plain string")
			return true
		}
		pattern, err := strconv.Unquote(lit.Value)
		if err != nil {
			t.Fatal(err)
		}
		c.mux.Handle(pattern, http.NotFoundHandler())
		c.patterns = append(c.patterns, pattern)
		return true
	})
	if len(c.patterns) < 30 {
		t.Fatalf("only %d routes found", len(c.patterns))
	}
	return c
}

func (c *routeCoverage) use(r *http.Request) {
	_, pattern := c.mux.Handler(r)
	c.used[pattern] = true
}

func (c *routeCoverage) check(t *testing.T) {
	t.Helper()
	known := map[string]bool{}
	for _, pattern := range c.patterns {
		known[pattern] = true
		reason, excused := notInLeakTest[pattern]
		switch {
		case !c.used[pattern] && !excused:
			t.Errorf("%s is not used by the leak test; use it there, or explain in notInLeakTest why it cannot leak", pattern)
		case c.used[pattern] && excused:
			t.Errorf("%s is used by the leak test, but excused (%s)", pattern, reason)
		}
	}
	for pattern, reason := range notInLeakTest {
		if !known[pattern] || strings.TrimSpace(reason) == "" {
			t.Errorf("notInLeakTest has an outdated or unexplained entry %s", pattern)
		}
	}
}
