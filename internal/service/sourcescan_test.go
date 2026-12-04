package service

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var forbiddenSelectors = []string{
	"RemoteAddr", "UserAgent", "Referer", "Cookie", "Cookies", "AddCookie",
	"Form", "PostForm", "FormValue", "PostFormValue", "ParseForm",
	"ParseMultipartForm", "MultipartForm", "MultipartReader", "Query",
	"RawQuery", "Host", "TLS", "BasicAuth", "Trailer", "RequestURI",
}

// scanSource reports every use of request data the privacy rules forbid.
// There is no type information, so r.Header is told apart from w.Header() by
// being a field rather than a call, and the http.Header type is allowed by
// its package identifier.
func scanSource(fset *token.FileSet, f *ast.File) []string {
	var found []string
	report := func(pos token.Pos, what string) {
		found = append(found, fmt.Sprintf("%s: %s", fset.Position(pos), what))
	}
	callFuns := map[ast.Expr]bool{}
	allowedGet := map[*ast.SelectorExpr]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		callFuns[call.Fun] = true
		// x.Header.Get("Content-Type") is the only permitted header read.
		if get, ok := call.Fun.(*ast.SelectorExpr); ok && get.Sel.Name == "Get" && len(call.Args) == 1 {
			if hdr, ok := get.X.(*ast.SelectorExpr); ok && hdr.Sel.Name == "Header" {
				if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if s, _ := strconv.Unquote(lit.Value); s == "Content-Type" || s == "Content-Length" {
						allowedGet[hdr] = true
					}
				}
			}
		}
		return true
	})
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if slices.Contains(forbiddenSelectors, x.Sel.Name) {
				report(x.Pos(), "forbidden selector "+x.Sel.Name)
			}
			if x.Sel.Name == "Header" && !callFuns[x] && !allowedGet[x] {
				if id, ok := x.X.(*ast.Ident); !ok || id.Name != "http" {
					report(x.Pos(), "request header access")
				}
			}
		case *ast.BasicLit:
			if x.Kind == token.STRING && strings.Contains(strings.ToLower(x.Value), "forwarded") {
				report(x.Pos(), "forwarded header name")
			}
		}
		return true
	})
	return found
}

func scanDirs(t *testing.T, dirs ...string) []string {
	t.Helper()
	var all []string
	for _, dir := range dirs {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no files in %s", dir)
		}
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, name, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, scanSource(fset, f)...)
		}
	}
	return all
}

func TestSourceHasNoRequestDataAccess(t *testing.T) {
	if found := scanDirs(t, ".", filepath.Join("..", "counts"), filepath.Join("..", "metrics"), filepath.Join("..", "..", "cmd", "updates")); len(found) > 0 {
		t.Fatalf("privacy violations:\n%s", strings.Join(found, "\n"))
	}
}

// A scanner that matches nothing would pass silently, so prove each rule fires.
func TestScannerDetectsViolations(t *testing.T) {
	bad := map[string]string{
		"RemoteAddr":     `r.RemoteAddr`,
		"UserAgent":      `r.UserAgent()`,
		"Referer":        `r.Referer()`,
		"Cookie":         `r.Cookie("a")`,
		"Cookies":        `r.Cookies()`,
		"Form":           `r.Form`,
		"PostForm":       `r.PostForm`,
		"FormValue":      `r.FormValue("a")`,
		"URL.Query":      `r.URL.Query()`,
		"RawQuery":       `r.URL.RawQuery`,
		"Host":           `r.Host`,
		"TLS":            `r.TLS`,
		"BasicAuth":      `r.BasicAuth()`,
		"header field":   `r.Header`,
		"header index":   `r.Header["X-Real-Ip"]`,
		"header get":     `r.Header.Get("User-Agent")`,
		"header dynamic": `r.Header.Get(name)`,
		"forwarded":      `"x-forwarded-for"`,
		"forwarded bare": `"Forwarded"`,
		"request uri":    `r.RequestURI`,
	}
	for name, expr := range bad {
		t.Run("bad/"+name, func(t *testing.T) {
			if got := scanSnippet(t, expr); len(got) == 0 {
				t.Errorf("%s not detected", expr)
			}
		})
	}
	good := []string{
		`w.Header().Set("X", "y")`,
		`r.Header.Get("Content-Type")`,
		`r.Header.Get("Content-Length")`,
		`var _ http.Header`,
		`r.URL.Path`,
		`r.Method`,
	}
	for _, expr := range good {
		t.Run("good/"+expr, func(t *testing.T) {
			if got := scanSnippet(t, expr); len(got) != 0 {
				t.Errorf("%s flagged: %v", expr, got)
			}
		})
	}
}

func scanSnippet(t *testing.T, expr string) []string {
	t.Helper()
	src := "package p\nfunc f() {\n_ = func() { " + stmt(expr) + " }\n}\n"
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "snippet.go", src, 0)
	if err != nil {
		t.Fatalf("%v\n%s", err, src)
	}
	return scanSource(fset, f)
}

func stmt(expr string) string {
	if strings.HasPrefix(expr, "var ") {
		return expr
	}
	return "_ = " + expr
}
