package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// The guards of the rules in AGENTS.md, which names each of them.

const module = "github.com/d0u9/daily-digest"

// goFiles parses every Go file of the project, by path.
func goFiles(t *testing.T) (*token.FileSet, map[string]*ast.File) {
	t.Helper()
	set, files := token.NewFileSet(), map[string]*ast.File{}
	err := fs.WalkDir(os.DirFS("."), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || path.Ext(name) != ".go" {
			return err
		}
		files[name], err = parser.ParseFile(set, name, nil, parser.ParseComments)
		return err
	})
	if err != nil || len(files) == 0 {
		t.Fatalf("%d files, error %v", len(files), err)
	}
	return set, files
}

func read(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// imports lists what a file imports.
func imports(t *testing.T, file *ast.File) []string {
	t.Helper()
	var names []string
	for _, i := range file.Imports {
		if i.Name != nil && i.Name.Name == "." {
			t.Errorf("dot import of %s hides what a file uses", i.Path.Value)
		}
		name, err := strconv.Unquote(i.Path.Value)
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	return names
}

// Modules import only those below them, and nothing outside the standard
// library.
func TestGuardImports(t *testing.T) {
	allowed := map[string][]string{
		".":               {"internal/config", "internal/news", "internal/web"},
		"internal/config": {},
		"internal/news":   {},
		"internal/web":    {"internal/news"},
	}
	_, files := goFiles(t)
	for name, file := range files {
		below, known := allowed[path.Dir(name)]
		if !known {
			t.Errorf("%s: module is not in the list of modules", name)
		}
		for _, i := range imports(t, file) {
			own, isOwn := strings.CutPrefix(i, module+"/")
			first, _, _ := strings.Cut(i, "/")
			if i == "C" || i == "unsafe" {
				t.Errorf("%s imports %s", name, i)
			}
			if isOwn && !slices.Contains(below, own) || !isOwn && strings.Contains(first, ".") {
				t.Errorf("%s imports %s", name, i)
			}
		}
	}
}

// uses reports each owner.Name in a file that forbidden matches. The owner is
// the name of an imported package whatever the file calls it, else the last
// name before the dot, or empty when that is not a name.
func uses(t *testing.T, file *ast.File, forbidden *regexp.Regexp) []string {
	t.Helper()
	packages := map[string]string{}
	for i, name := range imports(t, file) {
		if renamed := file.Imports[i].Name; renamed != nil {
			packages[renamed.Name] = path.Base(name)
		}
	}
	var found []string
	ast.Inspect(file, func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok {
			owner := ""
			switch x := s.X.(type) {
			case *ast.Ident:
				owner = x.Name
				if name, ok := packages[x.Name]; ok {
					owner = name
				}
			case *ast.SelectorExpr:
				owner = x.Sel.Name
			}
			if name := owner + "." + s.Sel.Name; forbidden.MatchString(name) {
				found = append(found, name)
			}
		}
		return true
	})
	return found
}

// Only the entry point builds a logger or writes to the terminal.
func TestGuardLogging(t *testing.T) {
	forbidden := regexp.MustCompile(`^(slog\.(New.*|Default|SetDefault|(Debug|Info|Warn|Error)(Context)?|Log(Attrs)?)|fmt\.Print.*|os\.(Stdout|Stderr))$`)
	_, files := goFiles(t)
	for name, file := range files {
		if slices.Contains(imports(t, file), "log") {
			t.Errorf("%s imports log", name)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if f, ok := call.Fun.(*ast.Ident); ok && (f.Name == "print" || f.Name == "println") {
					t.Errorf("%s uses %s", name, f.Name)
				}
			}
			return true
		})
		if name == "main.go" || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if found := uses(t, file, forbidden); len(found) > 0 {
			t.Errorf("%s uses %v", name, found)
		}
	}
	if strings.Contains(read(t, "assets/static/app.js"), "console.") {
		t.Error("app.js writes to the console")
	}
}

// The service writes no file and starts no process. The names are refused on
// every owner, because an os.Root writes too; Link is also a method of
// news.Article, so it is refused on os and on a root only.
func TestGuardSideEffects(t *testing.T) {
	forbidden := regexp.MustCompile(`^(\w*\.(Create.*|WriteFile|OpenFile|Mkdir.*|Remove.*|Rename|Symlink|Truncate|Chmod|L?[Cc]hown|Chtimes|StartProcess|CopyFS)|(os|root)\.Link)$`)
	_, files := goFiles(t)
	for name, file := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		if found := uses(t, file, forbidden); len(found) > 0 {
			t.Errorf("%s uses %v", name, found)
		}
		if slices.Contains(imports(t, file), "os/exec") || slices.Contains(imports(t, file), "embed") {
			t.Errorf("%s starts processes or embeds files", name)
		}
	}
}

// Each file on disk is opened by the one module that reads it, and no path to
// it is written in the code.
func TestGuardFiles(t *testing.T) {
	reads := regexp.MustCompile(`^(os\.(Open.*|ReadFile|ReadDir|DirFS|Stat|Lstat|Readlink)|filepath\.(Walk.*|Glob|EvalSymlinks)|ioutil\..*)$`)
	allowed := map[string][]string{
		"main.go":                   {"os.DirFS"},
		"internal/config/config.go": {"os.ReadFile"},
		"internal/news/source.go":   {"os.OpenRoot"},
	}
	absolute := regexp.MustCompile(`^(~?/(bin|data|dev|etc|home|mnt|opt|private|proc|root|run|srv|sys|tmp|usr|var|Users|Volumes)(/|$)|~/|[A-Za-z]:\\)`)
	_, files := goFiles(t)
	for name, file := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		for _, found := range uses(t, file, reads) {
			if !slices.Contains(allowed[name], found) {
				t.Errorf("%s uses %s", name, found)
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if s, ok := n.(*ast.BasicLit); ok && s.Kind == token.STRING {
				if text, err := strconv.Unquote(s.Value); err != nil || absolute.MatchString(text) {
					t.Errorf("%s holds the path %s", name, s.Value)
				}
			}
			return true
		})
	}
}

func TestGuardFunctionLength(t *testing.T) {
	set, files := goFiles(t)
	for name, file := range files {
		for _, d := range file.Decls {
			if f, ok := d.(*ast.FuncDecl); ok {
				if lines := set.Position(f.End()).Line - set.Position(f.Pos()).Line + 1; lines > 100 {
					t.Errorf("%s: %s has %d lines", name, f.Name.Name, lines)
				}
			}
		}
	}
}

// Text for users lives in the locales; everything else is in English.
func TestGuardLanguage(t *testing.T) {
	// Tests about text in another script.
	allowed := []string{"internal/web/web_test.go"}
	kinds := []string{".go", ".html", ".css", ".js", ".md", ".yaml", ".svg", ""}
	err := fs.WalkDir(os.DirFS("."), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name == ".git" || name == "data" || name == "bin" || name == "assets/locales" {
				return fs.SkipDir
			}
			return nil
		}
		if !slices.Contains(kinds, path.Ext(name)) || name == "daily-digest" || slices.Contains(allowed, name) {
			return nil
		}
		for i, line := range strings.Split(read(t, name), "\n") {
			for _, r := range line {
				if unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) {
					t.Errorf("%s:%d: %q", name, i+1, r)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Base images and actions are named by hash, and Go has one version.
func TestGuardPins(t *testing.T) {
	docker, workflow := read(t, "Dockerfile"), read(t, ".github/workflows/image.yaml")
	images := regexp.MustCompile(`(?m)^FROM .*$`).FindAllString(docker, -1)
	actions := regexp.MustCompile(`(?m)uses: .*$`).FindAllString(workflow, -1)
	if len(images) == 0 || len(actions) == 0 {
		t.Fatalf("%d images, %d actions", len(images), len(actions))
	}
	for _, image := range images {
		if !regexp.MustCompile(`:[^@ ]+@sha256:[0-9a-f]{64}( AS \w+)?$`).MatchString(image) {
			t.Errorf("not pinned: %s", image)
		}
	}
	for _, action := range actions {
		if !regexp.MustCompile(`@[0-9a-f]{40} # v[0-9.]+$`).MatchString(action) {
			t.Errorf("not pinned: %s", action)
		}
	}
	version := regexp.MustCompile(`(?m)^go (.+)$`).FindStringSubmatch(read(t, "go.mod"))
	if version == nil || !strings.Contains(docker, "golang:"+version[1]+"-") {
		t.Errorf("the Dockerfile does not build with the Go version of go.mod, %v", version)
	}
}

// Every owner the ownership table names is in the code: a function, a type, a
// function of the templates or a key of the locales.
func TestGuardOwnershipTable(t *testing.T) {
	names := map[string]bool{}
	var messages map[string]string
	if err := json.Unmarshal([]byte(read(t, "assets/locales/en.json")), &messages); err != nil {
		t.Fatal(err)
	}
	for key := range messages {
		names[key] = true
	}
	_, files := goFiles(t)
	for file, tree := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				names[n.Name.Name] = true
			case *ast.TypeSpec:
				names[n.Name.Name] = true
			case *ast.CompositeLit:
				if s, ok := n.Type.(*ast.SelectorExpr); !ok || s.Sel.Name != "FuncMap" {
					return true
				}
				for _, element := range n.Elts {
					if pair, ok := element.(*ast.KeyValueExpr); ok {
						if key, ok := pair.Key.(*ast.BasicLit); ok {
							names[strings.Trim(key.Value, `"`)] = true
						}
					}
				}
			}
			return true
		})
	}
	rows := 0
	for _, line := range strings.Split(read(t, "OWNERSHIP.md"), "\n") {
		cells := strings.Split(line, "|")
		if len(cells) != 5 || strings.HasPrefix(cells[1], "-") || strings.TrimSpace(cells[1]) == "To do" {
			continue
		}
		rows++
		for _, name := range regexp.MustCompile("`([A-Za-z.]+)`").FindAllStringSubmatch(cells[2], -1) {
			if last := name[1][strings.LastIndex(name[1], ".")+1:]; !names[last] {
				t.Errorf("%q names %s, which is not in the code", strings.TrimSpace(cells[1]), name[1])
			}
		}
	}
	if rows == 0 {
		t.Error("no rows found")
	}
}

// AGENTS.md names every guard, and no guard that does not exist.
func TestGuardRulesFile(t *testing.T) {
	guard := regexp.MustCompile(`\bTestGuard\w+`)
	exist, named := map[string]bool{}, map[string]bool{}
	for _, name := range regexp.MustCompile(`(?m)^func (TestGuard\w+)`).FindAllStringSubmatch(read(t, "guard_test.go"), -1) {
		exist[name[1]] = true
	}
	for _, name := range guard.FindAllString(read(t, "AGENTS.md"), -1) {
		named[name] = true
	}
	if !maps.Equal(exist, named) {
		t.Errorf("guards %v, AGENTS.md names %v", slices.Sorted(maps.Keys(exist)), slices.Sorted(maps.Keys(named)))
	}
}
