package childproc

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCommandKeepsOwnSecretsBack(t *testing.T) {
	t.Setenv("GOORU_ENCRYPTION_KEY", "secret")
	t.Setenv("CHILDPROC_TEST", "kept")
	cmd := Command("program", "argument")
	for _, entry := range cmd.Env {
		if strings.HasPrefix(entry, "GOORU_") {
			t.Errorf("child process gets %s", strings.SplitN(entry, "=", 2)[0])
		}
	}
	if !slices.Contains(cmd.Env, "CHILDPROC_TEST=kept") {
		t.Error("child process lost an unrelated variable")
	}
	if withoutOwn([]string{"GOORU_X=1"}) == nil {
		t.Error("an empty environment must not turn into the inherited one")
	}
}

// Three mistakes that leak in protected mode, and that look harmless where they
// are made: starting a program with the whole environment, writing to the
// computer's temporary folder, and listening for connections from anybody. The
// web server itself uses net/http and has accounts.
func TestProductionCodeLeavesDangerousCallsAlone(t *testing.T) {
	// The root of a cache that is itself encrypted in protected mode.
	mayNameTempDir := map[string]bool{"internal/serve/media_cache_transition.go": true}

	mayListen := map[string]string{
		"internal/ipc/ipc.go":           "a socket in a folder that only the user can enter",
		"internal/serve/video_input.go": "every request needs a password",
	}

	root, files := productionFiles(t)
	for _, name := range files {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, filepath.Join(root, name), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range file.Imports {
			if imp.Path.Value == `"os/exec"` && name != "internal/childproc/childproc.go" {
				t.Errorf("%s imports os/exec; start programs with internal/childproc", name)
			}
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			line := fset.Position(call.Pos()).Line
			pkg, ok := sel.X.(*ast.Ident)
			if ok && pkg.Name == "net" && strings.HasPrefix(sel.Sel.Name, "Listen") && mayListen[name] == "" {
				t.Errorf("%s:%d accepts connections, which every user of the computer can make; say in mayListen what keeps them out", name, line)
			}
			if !ok || pkg.Name != "os" {
				return true
			}
			switch sel.Sel.Name {
			case "StartProcess":
				t.Errorf("%s:%d starts a process; use internal/childproc", name, line)
			case "TempDir":
				if !mayNameTempDir[name] {
					t.Errorf("%s:%d uses the computer's temporary folder", name, line)
				}
			case "CreateTemp", "MkdirTemp":
				if dir, ok := call.Args[0].(*ast.BasicLit); ok && dir.Value == `""` {
					t.Errorf("%s:%d writes to the computer's temporary folder; keep the data in memory or in a folder Gooru owns", name, line)
				}
			}
			return true
		})
	}
}

// productionFiles lists the Go files of the module, new ones included.
func productionFiles(t *testing.T) (string, []string) {
	t.Helper()
	out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Skipf("not in a git checkout: %v", err)
	}
	root := strings.TrimSpace(string(out))
	out, err = exec.Command("git", "-C", root, "ls-files", "--cached", "--others", "--exclude-standard", "--", "*.go").Output()
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for name := range strings.Lines(string(out)) {
		name = strings.TrimSpace(name)
		if strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, "scripts/") {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, name)); err == nil {
			files = append(files, name)
		}
	}
	if len(files) == 0 {
		t.Fatal("no Go files found")
	}
	return root, files
}
