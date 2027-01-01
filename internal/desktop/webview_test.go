package desktop

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// On Windows, pageIn goes by fields that Wails has for itself, so a newer Wails could take them away.
// Then screens open in windows of WebView2, with its title bar, and Windows 10 has square corners. Any
// system can tell by the source.
func TestWailsHasItsWebView(t *testing.T) {
	wails, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/wailsapp/wails/v3").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ file, in, field, want string }{
		{"pkg/application/webview_window.go", "WebviewWindow", "impl", "webviewWindowImpl"},
		{"pkg/application/webview_window_windows.go", "windowsWebviewWindow", "chromium", "*edge.Chromium"},
		{"internal/webview2/pkg/edge/chromium.go", "Chromium", "environment", "*ICoreWebView2Environment"},
		{"internal/webview2/pkg/edge/chromium.go", "Chromium", "controller", "*ICoreWebView2Controller"},
	} {
		path := filepath.Join(strings.TrimSpace(string(wails)), filepath.FromSlash(c.file))
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Error(err)
			continue
		}
		got := ""
		ast.Inspect(file, func(n ast.Node) bool {
			kind, ok := n.(*ast.TypeSpec)
			if !ok || kind.Name.Name != c.in {
				return true
			}
			if fields, ok := kind.Type.(*ast.StructType); ok {
				for _, field := range fields.Fields.List {
					for _, name := range field.Names {
						if name.Name == c.field {
							got = types.ExprString(field.Type)
						}
					}
				}
			}
			return false
		})
		if got != c.want {
			t.Errorf("%s.%s in %s is %q, want %q: see pageIn", c.in, c.field, c.file, got, c.want)
		}
	}
}
