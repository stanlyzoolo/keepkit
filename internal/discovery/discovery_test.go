package discovery

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0755); err != nil {
		t.Fatal(err)
	}
}

func TestHomebrewInventory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Homebrew needs Unix file modes")
	}
	root := t.TempDir()
	cellar := filepath.Join(root, "Cellar")
	for _, v := range []string{"1.0.0", "2.0.0_1"} {
		dir := filepath.Join(cellar, "ripgrep", v)
		put(t, filepath.Join(dir, "INSTALL_RECEIPT.json"), `{"installed_on_request":true}`)
		put(t, filepath.Join(dir, ".brew", "ripgrep.rb"), `homepage "https://github.com/BurntSushi/ripgrep"`)
		put(t, filepath.Join(dir, "bin", "rg"), "#!/bin/sh\ntouch "+filepath.Join(root, "executed"))
	}
	put(t, filepath.Join(cellar, "pcre2", "10.44", "INSTALL_RECEIPT.json"), `{"installed_on_request":false}`)
	put(t, filepath.Join(cellar, "onig", "4.1", "INSTALL_RECEIPT.json"), `{"installed_as_dependency":true}`)
	put(t, filepath.Join(cellar, "bad", "1.0", "INSTALL_RECEIPT.json"), "invalid")
	t.Setenv("PATH", filepath.Join(cellar, "ripgrep", "2.0.0_1", "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	s := inventory(t.Context(), "brew", cellar)
	if s.Problem != "" || len(s.Items) != 3 || !s.Items[0].Dependency || !s.Items[1].Dependency {
		t.Fatal(s)
	}
	it := s.Items[2]
	if it.Command != "rg" || it.Package != "ripgrep" || it.Version != "2.0.0" || it.Dependency || !it.OnPath || it.Repo != "github.com/BurntSushi/ripgrep" {
		t.Fatalf("%+v", it)
	}
	if _, err := os.Stat(filepath.Join(root, "executed")); !os.IsNotExist(err) {
		t.Fatal("scan ran a candidate")
	}
	if err := os.Mkdir(filepath.Join(root, "opt"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(cellar, "ripgrep", "1.0.0"), filepath.Join(root, "opt", "ripgrep")); err != nil {
		t.Fatal(err)
	}
	if current, ok := it.Current(); !ok || current.Version != "1.0.0" {
		t.Fatal("did not follow linked keg", current)
	}
}

func npmRoot(t *testing.T, prefix string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		return filepath.Join(prefix, "node_modules")
	}
	return filepath.Join(prefix, "lib", "node_modules")
}

func linkNpm(t *testing.T, root, pkg, name, bin string) {
	t.Helper()
	target := filepath.Join(root, pkg, bin)
	put(t, target, "")
	if runtime.GOOS == "windows" {
		put(t, filepath.Join(filepath.Dir(root), name+".cmd"), `"%dp0%\`+filepath.Join("node_modules", pkg, bin)+`" %*`)
		return
	}
	link := filepath.Join(filepath.Dir(filepath.Dir(root)), "bin", name)
	if err := os.MkdirAll(filepath.Dir(link), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(link); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func TestNpmShimMatches(t *testing.T) {
	target := `node_modules\@org\cli\index.js`
	script := "@ECHO off\r\n" + `endLocal & goto #_undefined_# 2>NUL || title %COMSPEC% & "%_prog%"  "%dp0%\node_modules\@org\cli\index.js" %*` + "\r\n"
	if !npmShimMatches(script, target) || npmShimMatches(script, `node_modules\other\index.js`) ||
		npmShimMatches(script+script, target) || npmShimMatches("REM "+script[strings.Index(script, `"%dp0%`):], target) {
		t.Fatal("expected a single invocation of the selected package")
	}
}

func TestCargoAndNpm(t *testing.T) {
	root := t.TempDir()
	put(t, filepath.Join(root, ".crates2.json"), `{"installs":{"ripgrep 14.1.1 (registry+example)":{"bins":["rg","missing","../bad"]}}}`)
	put(t, filepath.Join(root, "bin", "rg"), "")
	put(t, filepath.Join(root, "registry", "src", "local", "ripgrep-14.1.1", "Cargo.toml"), `repository = "https://github.com/BurntSushi/ripgrep"`)
	cargo := inventory(t.Context(), "cargo", root)
	if len(cargo.Items) != 1 || cargo.Items[0].Command != "rg" || cargo.Items[0].Version != "14.1.1" || cargo.Items[0].Repo != "github.com/BurntSushi/ripgrep" {
		t.Fatal(cargo)
	}
	dir := npmRoot(t, root)
	linkNpm(t, dir, "@org/cli", "cli", "b.js")
	linkNpm(t, dir, "typescript", "tsc", "cli")
	path := filepath.Join(dir, "@org", "cli", "package.json")
	put(t, path, `{"name":"@org/cli","version":"1.0.2","repository":{"url":"git+https://github.com/owner/project.git"},"bin":{"abc":"a.js","cli":"b.js"}}`)
	put(t, filepath.Join(dir, "typescript", "package.json"), `{"name":"typescript","version":"5.0.0","bin":{"tsserver":"server","tsc":"cli"}}`)
	put(t, filepath.Join(dir, "no-bin", "package.json"), `{"name":"no-bin"}`)
	put(t, filepath.Join(dir, "bad", "package.json"), `{"name":"bad","bin":{"-flag":"index.js"}}`)
	npm := inventory(t.Context(), "npm", dir)
	if len(npm.Items) != 2 || npm.Items[0].Command != "cli" || npm.Items[0].Repo != "github.com/owner/project" || npm.Items[1].Command != "tsc" {
		t.Fatal(npm)
	}
	put(t, path, `{"name":"@org/cli","version":"2.0.0","bin":"index.js"}`)
	linkNpm(t, dir, "@org/cli", "cli", "index.js")
	if it, ok := npm.Items[0].Current(); !ok || it.Version != "2.0.0" {
		t.Fatal(it)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, ok := npm.Items[0].Current(); ok {
		t.Fatal("missing package still present")
	}
}

func TestGoInventory(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Base(exe)
	it := goItem(filepath.Dir(exe), file)
	if it.Command != strings.TrimSuffix(file, exeSuffix()) || !strings.Contains(it.Package, "keepkit/internal/discovery") {
		t.Fatalf("%+v", it)
	}
	if _, ok := it.Current(); !ok {
		t.Fatal("cannot read recorded Go install")
	}
}

func TestScanIsolatedManagers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixtures")
	}
	root := t.TempDir()
	t.Setenv("PATH", root)
	if got := Scan(context.Background()); len(got) != 0 {
		t.Fatal(got)
	}
	put(t, filepath.Join(root, "brew"), "#!/bin/sh\nexit 1")
	put(t, filepath.Join(root, "npm"), "#!/bin/sh\necho '"+root+"/lib/node_modules'")
	put(t, filepath.Join(root, "lib", "node_modules", "jest", "package.json"), `{"name":"jest","bin":"jest.js","version":"2.1"}`)
	linkNpm(t, npmRoot(t, root), "jest", "jest", "jest.js")
	got := Scan(t.Context())
	if len(got) != 2 || got[0].Problem != "check brew --cellar" || got[1].Problem != "" || len(got[1].Items) != 1 {
		t.Fatal(got)
	}
}

func TestSavedCommandSurvivesNewAliases(t *testing.T) {
	root := npmRoot(t, t.TempDir())
	linkNpm(t, root, "pkg", "tool", "cli.js")
	manifest := filepath.Join(root, "pkg", "package.json")
	put(t, manifest, `{"name":"pkg","version":"1.0.0","bin":{"tool":"cli.js"}}`)
	npm := inventory(t.Context(), "npm", root).Items[0]
	put(t, manifest, `{"name":"pkg","version":"2.0.0","bin":{"helper":"more.js","tool":"cli.js"}}`)
	if it, ok := npm.Current(); !ok || it.Command != "tool" || it.Version != "2.0.0" {
		t.Errorf("npm lost saved command: %+v", it)
	}
	put(t, manifest, `{"name":"pkg","version":"2.1.0","bin":{"helper":"more.js"}}`)
	if _, ok := npm.Current(); ok {
		t.Error("switched to an unrelated npm binary")
	}
	if runtime.GOOS == "windows" {
		return
	}
	keg := filepath.Join(root, "example", "1.0.0")
	put(t, filepath.Join(keg, "INSTALL_RECEIPT.json"), `{"installed_on_request":true}`)
	put(t, filepath.Join(keg, "bin", "tool"), "")
	brew := inventory(t.Context(), "brew", root).Items[0]
	put(t, filepath.Join(keg, "bin", "example"), "")
	if it, ok := brew.Current(); !ok || it.Command != "tool" {
		t.Errorf("Homebrew lost saved command: %+v", it)
	}
}

func TestInventoryProblems(t *testing.T) {
	root := t.TempDir()
	if s := inventory(t.Context(), "cargo", root); s.Problem != "" {
		t.Fatal("no crates installed:", s)
	}
	put(t, filepath.Join(root, ".crates2.json"), "broken private metadata")
	put(t, filepath.Join(root, "file"), "")
	for _, tt := range []struct{ manager, dir, want string }{
		{"cargo", root, "check .crates2.json"},
		{"npm", "relative private path", "check npm root -g"},
		{"go", filepath.Join(root, "file"), "check folder access"},
	} {
		if got := inventory(t.Context(), tt.manager, tt.dir); got.Problem != tt.want {
			t.Errorf("%s: %+v", tt.manager, got)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := inventory(ctx, "go", root); got.Problem != scanTimeout {
		t.Fatal(got)
	}
}
