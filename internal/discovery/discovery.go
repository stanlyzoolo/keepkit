// Package discovery reads local package metadata without running candidate tools.
package discovery

import (
	"context"
	"debug/buildinfo"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/stanlyzoolo/keepkit/internal/proc"
	"golang.org/x/mod/semver"
)

// Ref identifies one installation even when PATH or the display name changes.
// Root is the Cellar, Cargo install root, Go bin directory or global node_modules.
type Ref struct {
	Manager     string `yaml:"manager"`
	Root        string `yaml:"root"`
	Package     string `yaml:"package"`
	Command     string `yaml:"command"`
	CargoSource string `yaml:"cargo_source,omitempty"`
}

type Item struct {
	Ref
	Version, Repo, Path string
	Dependency, OnPath  bool
}

type Source struct {
	Manager string
	Items   []Item
	Problem string // Static diagnostic. Never expose manager output or environment values.
}

var commandName = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._+@-]*$`)
var packageName = regexp.MustCompile(`^@?[a-zA-Z0-9_][a-zA-Z0-9._+~-]*(/[a-zA-Z0-9_][a-zA-Z0-9._+~-]*)*$`)
var brewOrigin = regexp.MustCompile(`(?m)^\s*(?:homepage|url|head)\s+["']([^"']+)`)
var cargoOrigin = regexp.MustCompile(`(?m)^repository\s*=\s*["']([^"']+)`)
var github = regexp.MustCompile(`(?i)(?:^|[/:@])github\.com[/:]([a-z0-9-]+/[a-z0-9_.-]+)`)
var versionText = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,80}$`)

func ValidCommand(name string) bool { return commandName.MatchString(name) && len(name) <= 160 }

func repository(raw string) string {
	if m := github.FindStringSubmatch(raw); m != nil {
		return "github.com/" + strings.TrimSuffix(m[1], ".git")
	}
	return ""
}

func read(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	data, _ := io.ReadAll(io.LimitReader(f, 4<<20))
	return data
}

func query(ctx context.Context, exe string, args ...string) string {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = append(os.Environ(), "HOMEBREW_NO_AUTO_UPDATE=1", "HOMEBREW_NO_ANALYTICS=1", "GOTOOLCHAIN=local", "NPM_CONFIG_OFFLINE=true", "NPM_CONFIG_UPDATE_NOTIFIER=false")
	proc.PrepareProbe(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// ManagerRoot queries the same executable the caller will use. In
// particular, npm and brew can each have several independent prefixes.
func ManagerRoot(ctx context.Context, manager, executable string) string {
	switch manager {
	case "brew":
		return query(ctx, executable, "--cellar")
	case "cargo":
		for _, key := range []string{"CARGO_INSTALL_ROOT", "CARGO_HOME"} {
			if root := os.Getenv(key); root != "" {
				return root
			}
		}
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, ".cargo")
		}
	case "go":
		var env struct{ GOBIN, GOPATH string }
		if json.Unmarshal([]byte(query(ctx, executable, "env", "-json", "GOBIN", "GOPATH")), &env) != nil {
			return ""
		}
		if env.GOBIN != "" {
			return env.GOBIN
		}
		if parts := filepath.SplitList(env.GOPATH); len(parts) > 0 {
			return filepath.Join(parts[0], "bin")
		}
	case "npm":
		return query(ctx, executable, "root", "-g")
	}
	return ""
}

const scanTimeout = "timed out · retry"

// RootHint uses fixed instructions because a manager may print arbitrary
// terminal text or private configuration when its query fails.
func RootHint(manager string) string {
	switch manager {
	case "brew":
		return "check brew --cellar"
	case "cargo":
		return "check Cargo home"
	case "go":
		return "check go env GOBIN GOPATH"
	case "npm":
		return "check npm root -g"
	default:
		return "check install path"
	}
}

// Scan probes managers concurrently but returns them in a stable order.
func Scan(ctx context.Context) []Source {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	// One slow manager should not hide completed scans. Reserve a slot per
	// detected source and replace it only when that source finishes.
	var results []Source
	done := make(chan Source, 4)
	for _, manager := range []string{"brew", "cargo", "go", "npm"} {
		exe, err := exec.LookPath(manager)
		if err != nil {
			continue
		}
		results = append(results, Source{Manager: manager, Problem: scanTimeout})
		go func() {
			probe, stop := context.WithTimeout(ctx, 4*time.Second)
			defer stop()
			root := ManagerRoot(probe, manager, exe)
			if probe.Err() != nil {
				done <- Source{Manager: manager, Problem: scanTimeout}
				return
			}
			done <- inventory(ctx, manager, root)
		}()
	}
	for range results {
		select {
		case src := <-done:
			for i := range results {
				if results[i].Manager == src.Manager {
					results[i] = src
					break
				}
			}
		case <-ctx.Done():
			return results
		}
	}
	return results
}

func inventory(ctx context.Context, manager, root string) Source {
	s := Source{Manager: manager}
	if !filepath.IsAbs(root) || strings.IndexFunc(root, unicode.IsControl) >= 0 {
		s.Problem = RootHint(manager)
		return s
	}
	var items []Item
	if manager == "cargo" {
		var invalid bool
		items, invalid = cargoItems(root)
		if invalid {
			s.Problem = "check .crates2.json"
		}
	} else {
		entries, err := os.ReadDir(root)
		if err != nil && !os.IsNotExist(err) {
			s.Problem = "check folder access"
			return s
		}
		var packages []string
		for _, e := range entries {
			name := e.Name()
			if manager == "npm" && strings.HasPrefix(name, "@") {
				children, _ := os.ReadDir(filepath.Join(root, name))
				for _, child := range children {
					packages = append(packages, name+"/"+child.Name())
				}
			} else {
				packages = append(packages, name)
			}
		}
		for _, pkg := range packages {
			if ctx.Err() != nil {
				s.Problem = scanTimeout
				break
			}
			if !packageName.MatchString(pkg) {
				continue
			}
			var item Item
			switch manager {
			case "brew":
				item = brewItem(root, pkg, "")
			case "go":
				item = goItem(root, pkg)
			case "npm":
				item = npmItem(root, pkg, "")
			}
			if item.Command != "" {
				items = append(items, item)
			}
		}
	}
	for _, item := range items {
		if !item.valid() {
			continue
		}
		if !versionText.MatchString(item.Version) {
			item.Version = ""
		}
		if path, err := exec.LookPath(item.Command); err == nil && item.Path != "" {
			first, e1 := os.Stat(path)
			candidate, e2 := os.Stat(item.Path)
			item.OnPath = e1 == nil && e2 == nil && os.SameFile(first, candidate)
		}
		s.Items = append(s.Items, item)
	}
	slices.SortFunc(s.Items, func(a, b Item) int { return strings.Compare(a.Command, b.Command) })
	return s
}

func (r Ref) valid() bool {
	return filepath.IsAbs(r.Root) && ValidCommand(r.Command) && packageName.MatchString(r.Package)
}

// Current reads the selected manager again after a restart or an update. A
// missing installation must not silently switch to another copy on PATH.
func (r Ref) Current() (Item, bool) {
	if !r.valid() {
		return Item{}, false
	}
	var it Item
	switch r.Manager {
	case "brew":
		it = brewItem(r.Root, r.Package, r.Command)
	case "go":
		it = goItem(r.Root, r.Command+exeSuffix())
	case "npm":
		it = npmItem(r.Root, r.Package, r.Command)
	case "cargo":
		items, _ := cargoItems(r.Root)
		for _, i := range items {
			// Older trackers have no source. Resolve it from the live install
			// and return the full identity for review and launch checks.
			candidate := r
			if candidate.CargoSource == "" {
				candidate.CargoSource = i.CargoSource
			}
			if i.Ref == candidate {
				r = candidate
				it = i
				break
			}
		}
	}
	if !versionText.MatchString(it.Version) {
		it.Version = ""
	}
	if it.Ref != r {
		return Item{}, false
	}
	return it, true
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func goItem(root, file string) Item {
	path := filepath.Join(root, file)
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return Item{}
	}
	bi, err := buildinfo.ReadFile(path)
	if err != nil || bi.Path == "command-line-arguments" || bi.Main.Path == "" {
		return Item{}
	}
	return Item{Ref: Ref{Manager: "go", Root: root, Package: bi.Path, Command: strings.TrimSuffix(file, exeSuffix())}, Path: path,
		Version: strings.TrimPrefix(bi.Main.Version, "v"), Repo: repository(bi.Main.Path)}
}

// Registry installs store the upstream repository in the cached crate
// manifest. The registry URL itself points to an index, not to the tool.
func cargoRepo(root string, fields []string) string {
	if len(fields) > 2 && strings.HasPrefix(fields[2], "(git+") {
		return repository(fields[2])
	}
	if !versionText.MatchString(fields[1]) {
		return ""
	}
	registry := filepath.Join(root, "registry", "src")
	dirs, _ := os.ReadDir(registry)
	for _, dir := range dirs {
		file := filepath.Join(registry, dir.Name(), fields[0]+"-"+fields[1], "Cargo.toml")
		if m := cargoOrigin.FindSubmatch(read(file)); m != nil {
			return repository(string(m[1]))
		}
	}
	return ""
}

// Persist only the source category. A Git URL can contain credentials.
func cargoSource(fields []string) string {
	if len(fields) == 3 {
		switch fields[2] {
		case "(registry+https://github.com/rust-lang/crates.io-index)", "(sparse+https://index.crates.io/)":
			return "crates.io"
		}
	}
	return "external"
}

func cargoItems(root string) ([]Item, bool) {
	var data struct {
		Installs map[string]struct{ Bins []string }
	}
	file := filepath.Join(root, ".crates2.json")
	if _, err := os.Stat(file); os.IsNotExist(err) {
		return nil, false
	}
	if json.Unmarshal(read(file), &data) != nil || data.Installs == nil {
		return nil, true
	}
	var items []Item
	for key, entry := range data.Installs {
		fields := strings.Fields(key)
		if len(fields) < 2 || !ValidCommand(fields[0]) {
			continue
		}
		repo := cargoRepo(root, fields)
		for _, bin := range entry.Bins {
			if !ValidCommand(bin) {
				continue
			}
			path := filepath.Join(root, "bin", bin)
			if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
				continue
			}
			ref := Ref{Manager: "cargo", Root: root, Package: fields[0],
				Command: strings.TrimSuffix(bin, exeSuffix()), CargoSource: cargoSource(fields)}
			items = append(items, Item{Ref: ref, Version: fields[1], Repo: repo, Path: path})
		}
	}
	return items, false
}

func npmItem(root, pkg, savedCommand string) Item {
	var m struct {
		Name, Version, Homepage string
		Repository              json.RawMessage
		Bin                     json.RawMessage
	}
	if json.Unmarshal(read(filepath.Join(root, pkg, "package.json")), &m) != nil || m.Name != pkg {
		return Item{}
	}
	// The package manifest alone does not establish who owns a shared bin
	// link. Only consider aliases actually pointing at this package.
	preferred := filepath.Base(pkg)
	var bins map[string]string
	var single string
	if json.Unmarshal(m.Bin, &single) == nil {
		bins = map[string]string{preferred: single}
	} else if json.Unmarshal(m.Bin, &bins) != nil {
		return Item{}
	}
	var names []string
	for n := range bins {
		if ValidCommand(n) && (savedCommand == "" || n == savedCommand) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	if i := slices.Index(names, preferred); i > 0 {
		names = slices.Insert(slices.Delete(names, i, i+1), 0, preferred)
	}
	var name, path string
	for _, n := range names {
		if link := npmExecutable(root, pkg, n, bins[n]); link != "" {
			name, path = n, link
			break
		}
	}
	if name == "" {
		return Item{}
	}
	var url string
	if json.Unmarshal(m.Repository, &url) != nil {
		var repo struct{ URL string }
		_ = json.Unmarshal(m.Repository, &repo)
		url = repo.URL
	}
	if url == "" {
		url = m.Homepage
	}
	return Item{Ref: Ref{Manager: "npm", Root: root, Package: pkg, Command: name}, Version: m.Version, Repo: repository(url), Path: path}
}

func npmExecutable(root, pkg, name, bin string) string {
	if !filepath.IsLocal(bin) {
		return ""
	}
	target := filepath.Join(root, pkg, bin)
	file, err := os.Stat(target)
	if err != nil || !file.Mode().IsRegular() {
		return ""
	}
	if runtime.GOOS == "windows" {
		prefix := filepath.Dir(root)
		shim := filepath.Join(prefix, name+".cmd")
		rel, err := filepath.Rel(prefix, target)
		if err != nil || !npmShimMatches(string(read(shim)), rel) {
			return ""
		}
		return shim
	}
	link := filepath.Join(filepath.Dir(filepath.Dir(root)), "bin", name)
	actual, err := os.Stat(link)
	if err != nil || !os.SameFile(file, actual) || actual.Mode().Perm()&0111 == 0 {
		return ""
	}
	return link
}

// npm's cmd-shim ends the invocation with a quoted, prefix-relative
// target and forwards all arguments. Reject unknown or ambiguous wrappers.
func npmShimMatches(script, rel string) bool {
	call, ok := strings.CutSuffix(strings.TrimSpace(script), "%*")
	if !ok || strings.Contains(call, "%*") {
		return false
	}
	line := strings.TrimSpace(call[strings.LastIndexByte(call, '\n')+1:])
	target := `"%dp0%\` + rel + `"`
	return line == target || (strings.Contains(line, `"%_prog%"`) && strings.HasSuffix(line, " "+target))
}

func brewItem(root, pkg, savedCommand string) Item {
	dir := filepath.Join(root, pkg)
	entries, _ := os.ReadDir(dir)
	best := ""
	for _, e := range entries {
		if !e.IsDir() || !versionText.MatchString(e.Name()) {
			continue
		}
		candidate, _, _ := strings.Cut(e.Name(), "_")
		current, _, _ := strings.Cut(best, "_")
		if best == "" || semver.Compare("v"+candidate, "v"+current) >= 0 {
			best = e.Name()
		}
	}
	if best == "" {
		return Item{}
	}
	// Prefer the keg linked by Homebrew when older installs coexist.
	canonical, _ := filepath.EvalSymlinks(dir)
	if linked, err := filepath.EvalSymlinks(filepath.Join(filepath.Dir(root), "opt", pkg)); err == nil && filepath.Dir(linked) == canonical {
		best = filepath.Base(linked)
	}
	keg := filepath.Join(dir, best)
	var receipt struct {
		Dependency *bool `json:"installed_as_dependency"`
		Requested  *bool `json:"installed_on_request"`
	}
	if json.Unmarshal(read(filepath.Join(keg, "INSTALL_RECEIPT.json")), &receipt) != nil {
		return Item{}
	}
	// New receipts can omit installed_as_dependency entirely. Import only
	// explicit requests by default, keeping uncertain cases in review.
	dep := true
	if receipt.Requested != nil {
		dep = !*receipt.Requested
	} else if receipt.Dependency != nil {
		dep = *receipt.Dependency
	}
	files, _ := os.ReadDir(filepath.Join(keg, "bin"))
	cmd := ""
	base, version, _ := strings.Cut(pkg, "@")
	for _, f := range files {
		if !ValidCommand(f.Name()) {
			continue
		}
		st, err := os.Stat(filepath.Join(keg, "bin", f.Name()))
		if err != nil || !st.Mode().IsRegular() || st.Mode()&0111 == 0 {
			continue
		}
		// During a refresh the original executable wins over any new
		// alias, even a new command matching the formula name.
		if f.Name() == savedCommand {
			cmd = savedCommand
			break
		}
		if cmd == "" || f.Name() == pkg || f.Name() == base || f.Name() == base+version {
			cmd = f.Name()
		}
	}
	path := ""
	if cmd == "" {
		if !dep {
			return Item{}
		}
		cmd = pkg
	} else {
		path = filepath.Join(keg, "bin", cmd)
	}
	formula := read(filepath.Join(keg, ".brew", pkg+".rb"))
	repo := ""
	for _, origin := range brewOrigin.FindAllSubmatch(formula, -1) {
		if repo = repository(string(origin[1])); repo != "" {
			break
		}
	}
	v, _, _ := strings.Cut(best, "_")
	return Item{Ref: Ref{Manager: "brew", Root: root, Package: pkg, Command: cmd}, Version: v, Repo: repo, Dependency: dep, Path: path}
}
