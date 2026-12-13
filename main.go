package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"syscall"

	"bxtr/internal/executable"
	"bxtr/internal/plugins"
	"bxtr/internal/store"
)

// The same init.lua can be used on different machines. Validate substitutes
// the candidate at this exact line before the stable active link changes.
const loaderLine = `dofile((os.getenv("XDG_DATA_HOME") or (os.getenv("HOME") .. "/.local/share")) .. "/bxtr/active/loader.lua")`

// version is set by release builds with -ldflags "-X main.version=X.Y.Z".
var version string

// buildVersion reports the release version, else the module version that Go
// stamps from the Git checkout, else "dev".
func buildVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return "dev"
}

type app struct {
	list, config string
	store        store.Store
	// out receives the progress and results of a command.
	out io.Writer
}

func settings() (app, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return app{}, err
	}
	dir := func(key, fallback string) string {
		if v := os.Getenv(key); v != "" {
			return v
		}
		return filepath.Join(home, fallback)
	}
	conf := dir("XDG_CONFIG_HOME", ".config")
	rex := os.Getenv("REX_CONFIG")
	if rex == "" {
		rex = filepath.Join(conf, "rex", "init.lua")
	}
	paths := []string{filepath.Join(conf, "bxtr", "plugins.lua"), rex, filepath.Join(dir("XDG_DATA_HOME", ".local/share"), "bxtr")}
	for i, p := range paths {
		paths[i], err = filepath.Abs(p)
		if err != nil {
			return app{}, err
		}
	}
	return app{paths[0], paths[1], store.Store{Root: paths[2], LockPath: filepath.Join(filepath.Dir(paths[0]), "plugins.lock.json")}, os.Stdout}, nil
}

type index map[string]map[string]string

func (a app) readList(ctx context.Context) ([]byte, []plugins.Plugin, error) {
	src, err := os.ReadFile(a.list)
	if err != nil {
		return nil, nil, err
	}
	ps, err := plugins.Parse(ctx, src)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", a.list, err)
	}
	return src, ps, nil
}

func selectPlugin(ps []plugins.Plugin, name string) ([]plugins.Plugin, error) {
	if name == "" {
		return ps, nil
	}
	for _, p := range ps {
		if strings.EqualFold(p.Source, name) {
			return []plugins.Plugin{p}, nil
		}
	}
	return nil, fmt.Errorf("plugin %q is absent from the list", name)
}

func toolNames(p plugins.Plugin) []string {
	names := make([]string, 0, len(p.Tools))
	for name := range p.Tools {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (a app) install(ctx context.Context, name string) error {
	_, ps, err := a.readList(ctx)
	if err != nil {
		return err
	}
	ps, err = selectPlugin(ps, name)
	if err != nil {
		return err
	}
	for _, p := range ps {
		if err := a.installTools(ctx, p, toolNames(p)); err != nil {
			return err
		}
	}
	return nil
}

// installTools provisions the named tools of a plugin through mise and
// checks them against the plugin's signers.
func (a app) installTools(ctx context.Context, p plugins.Plugin, names []string) error {
	for _, bin := range names {
		if err := executable.Install(ctx, filepath.Dir(a.list), bin, p.Tools[bin]); err != nil {
			return fmt.Errorf("%s: %w", p.Source, err)
		}
		if _, err := a.resolveTool(ctx, p, bin); err != nil {
			return err
		}
		if signer := p.Signers[bin]; signer != "" {
			a.printf("%s: %s ready, attested by %s\n", p.Source, bin, signer)
			continue
		}
		a.printf("%s: %s ready\n", p.Source, bin)
	}
	return nil
}

// printf reports progress. A closed pipe must not undo a finished change, so
// a failed write is dropped.
func (a app) printf(format string, args ...any) {
	_, _ = fmt.Fprintf(a.out, format, args...)
}

// resolveTool finds a declared executable. When the plugin names its signer,
// it requires a GitHub attestation and returns Baxter's copy of those bytes.
func (a app) resolveTool(ctx context.Context, p plugins.Plugin, name string) (string, error) {
	binary, err := executable.Resolve(ctx, filepath.Dir(a.list), name, p.Tools[name])
	if err != nil {
		return "", fmt.Errorf("%s: %w; try bxtr tools install %s", p.Source, err, p.Source)
	}
	if signer := p.Signers[name]; signer != "" {
		attestations := executable.Attestations{Dir: filepath.Join(a.store.Root, "attestations")}
		binary, err = attestations.Verify(ctx, binary, p.Tools[name], signer)
		if err != nil {
			return "", fmt.Errorf("%s: %s: %w", p.Source, name, err)
		}
	}
	return binary, nil
}

func (a app) declarations(ps []plugins.Plugin) ([]store.Ref, error) {
	refs := make([]store.Ref, 0, len(ps))
	for _, p := range ps {
		refs = append(refs, store.Ref{Source: p.Source, Kind: p.Kind, Value: p.Ref})
		if !strings.EqualFold(p.Source, "DeepanshuMishraa/leaf") || p.Module == "" {
			continue
		}
		cfg, err := os.ReadFile(a.config)
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(cfg), "\n") {
			if strings.TrimSpace(line) == "-- >>> leaf >>>" {
				return nil, fmt.Errorf("%s contains Leaf's existing registration; run leaf rex uninstall and retry", a.config)
			}
		}
	}
	return refs, nil
}

func (a app) sync(ctx context.Context, reload bool) error {
	return a.store.WithLock(func() error {
		src, ps, err := a.readList(ctx)
		if err != nil {
			return err
		}
		lock, err := a.store.ReadLock()
		if err != nil {
			return err
		}
		return a.activate(ctx, candidate{src: src, plugins: ps, lock: lock, reload: reload})
	})
}

// candidate is a plugin list to install in place of the active generation.
type candidate struct {
	src     []byte
	plugins []plugins.Plugin
	// lock holds the pins that unchanged declarations keep. seed adds pins
	// that the command already resolved for declarations new to the lock.
	lock, seed []store.Pin
	// update resolves moving references again, for selected or for all.
	update   bool
	selected string
	// write replaces plugins.lua with src once Rex accepts the candidate.
	// original holds the bytes to restore, or nil if the file did not exist.
	write    bool
	original []byte
	reload   bool
}

// activate validates a candidate and makes it the active generation. It runs
// under the store lock. A candidate that fails leaves plugins.lua, the lock,
// and the active generation as they were. Only the lock and the generation
// share a journal: a process killed between the two writes leaves the new
// plugins.lua with the old installation, as a manual edit does, until bxtr sync.
func (a app) activate(ctx context.Context, c candidate) error {
	refs, err := a.declarations(c.plugins)
	if err != nil {
		return err
	}
	pins, err := a.store.Resolve(ctx, refs, append(slices.Clone(c.lock), c.seed...), c.update, c.selected)
	if err != nil {
		return err
	}
	installed, scripts, err := a.resolveInstallation(ctx, c.plugins, pins)
	if err != nil {
		return err
	}
	gen, err := a.store.NewGeneration()
	if err != nil {
		return err
	}
	if err := a.stage(ctx, gen, c.src, installed, scripts); err != nil {
		return errors.Join(err, os.RemoveAll(gen))
	}
	if c.write {
		// Resolving and validating take time. An edit saved meanwhile wins.
		if !a.listIs(c.original) {
			return errors.Join(fmt.Errorf("%s changed while Baxter worked; run the command again", a.list), os.RemoveAll(gen))
		}
		if err := store.WriteFile(a.list, c.src); err != nil {
			return errors.Join(fmt.Errorf("write %s: %w", a.list, err), a.restoreList(c), os.RemoveAll(gen))
		}
	}
	if err = a.store.Activate(gen, pins); err != nil {
		// Activate can fail after it switched the link, for example while it
		// removes its journal. The new list then matches the installation.
		if active, _ := os.Readlink(a.store.ActivePath()); c.write && filepath.Base(active) != filepath.Base(gen) {
			err = errors.Join(err, a.restoreList(c))
		}
		return err
	}
	for _, p := range pins {
		i := slices.IndexFunc(c.lock, func(v store.Pin) bool { return strings.EqualFold(v.Source, p.Source) })
		switch {
		case i < 0:
			a.printf("%s: %s\n", p.Source, p.Commit)
		case c.lock[i].Commit != p.Commit:
			a.printf("%s: %s -> %s\n", p.Source, c.lock[i].Commit, p.Commit)
		}
	}
	for _, old := range c.lock {
		if !slices.ContainsFunc(pins, func(v store.Pin) bool { return strings.EqualFold(v.Source, old.Source) }) {
			a.printf("%s: removed\n", old.Source)
		}
	}
	a.printf("Installed and validated %d plugin(s) on disk.\n", len(c.plugins))
	if !c.reload {
		return nil
	}
	if err := reloadRex(ctx); err != nil {
		return fmt.Errorf("files activated on disk; Rex reload failed: %w", err)
	}
	if err := confirmReload(ctx, gen, a.config); err != nil {
		return fmt.Errorf("files activated on disk; could not confirm live activation: %w", err)
	}
	if err := a.store.FinishActivation(); err != nil {
		return err
	}
	a.printf("Confirmed the new Baxter generation in the running Rex server.\n")
	return nil
}

// listIs reports whether plugins.lua holds want. A nil want means that the
// file does not exist.
func (a app) listIs(want []byte) bool {
	got, err := os.ReadFile(a.list)
	if want == nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	return err == nil && bytes.Equal(got, want)
}

// restoreList undoes the write of a candidate list, unless the write never
// landed or the file changed again. A list that did not exist is removed. A
// symlinked path keeps its link and loses the new file.
func (a app) restoreList(c candidate) error {
	if !a.listIs(c.src) {
		return nil
	}
	if c.original != nil {
		return store.WriteFile(a.list, c.original)
	}
	created, err := filepath.EvalSymlinks(a.list)
	if err != nil {
		return err
	}
	return os.Remove(created)
}

func (a app) resolveInstallation(ctx context.Context, ps []plugins.Plugin, pins []store.Pin) ([]plugins.Installed, index, error) {
	installed := make([]plugins.Installed, 0, len(ps))
	scripts := index{}
	for i, p := range ps {
		root, err := a.store.Checkout(ctx, pins[i])
		if err != nil {
			return nil, nil, err
		}
		if p.Module != "" {
			if _, err = store.SafeFile(root, p.Module); err != nil {
				return nil, nil, fmt.Errorf("%s module: %w", p.Source, err)
			}
		}
		scripts[strings.ToLower(p.Source)] = map[string]string{}
		for name, path := range p.Scripts {
			path, err = store.SafeFile(root, path)
			if err != nil {
				return nil, nil, fmt.Errorf("%s script %s: %w", p.Source, name, err)
			}
			scripts[strings.ToLower(p.Source)][name] = path
		}
		bins := map[string]string{}
		for _, name := range toolNames(p) {
			bins[name], err = a.resolveTool(ctx, p, name)
			if err != nil {
				return nil, nil, err
			}
		}
		installed = append(installed, plugins.Installed{Plugin: p, Root: root, Tools: bins})
	}
	return installed, scripts, nil
}

func (a app) stage(ctx context.Context, gen string, src []byte, installed []plugins.Installed, scripts index) error {
	snapshot := filepath.Join(gen, "plugins.lua")
	loader := filepath.Join(gen, "loader.lua")
	if err := os.WriteFile(snapshot, src, 0600); err != nil { // #nosec G703 -- gen is a private directory allocated by NewGeneration.
		return err
	}
	body, err := plugins.Render(snapshot, installed)
	if err != nil {
		return err
	}
	if err = os.WriteFile(loader, body, 0600); err != nil { // #nosec G703 -- gen is a private directory allocated by NewGeneration.
		return err
	}
	data, err := json.Marshal(scripts)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(gen, "scripts.json"), data, 0600); err != nil { // #nosec G703 -- gen is a private directory allocated by NewGeneration.
		return err
	}
	if err = plugins.Validate(ctx, a.config, loaderLine, loader); err != nil {
		return err
	}
	return nil
}

func reloadRex(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "rex", "config", "reload")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func confirmReload(ctx context.Context, gen, config string) error {
	loaded, err := serverGeneration(ctx)
	if err != nil {
		return err
	}
	if loaded == gen+" via "+config {
		return nil
	}
	return fmt.Errorf("server did not report Baxter generation %s from %s; check the server's --config and data directory", filepath.Base(gen), config)
}

// serverGeneration asks the running Rex server which generation it loaded and
// from which configuration, as "GENERATION via CONFIG". It returns "" for a
// server that has not loaded Baxter.
func serverGeneration(ctx context.Context) (string, error) {
	cmd := exec.CommandContext(ctx, "rex", "--autostart=false", "actions", "--json")
	// REX_CLIENT changes this command into a client-side action listing.
	cmd.Env = append(os.Environ(), "REX_CLIENT=")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("read Rex server actions: %w", err)
	}
	var report struct {
		Actions []struct{ Name, Description string }
	}
	if err := json.Unmarshal(out, &report); err != nil {
		return "", err
	}
	for _, action := range report.Actions {
		if action.Name == plugins.GenerationAction {
			return action.Description, nil
		}
	}
	return "", nil
}

func (a app) activeScripts() (index, error) {
	b, err := os.ReadFile(filepath.Join(a.store.ActivePath(), "scripts.json"))
	if err != nil {
		return nil, fmt.Errorf("read active scripts (run bxtr sync first): %w", err)
	}
	var scripts index
	if err = json.Unmarshal(b, &scripts); err != nil {
		return nil, err
	}
	return scripts, nil
}

func (a app) run(lease *os.File, args []string) error {
	scripts, err := a.activeScripts()
	if err != nil {
		return err
	}
	path := scripts[strings.ToLower(args[0])][args[1]]
	if path == "" {
		return fmt.Errorf("no active script %q for %q", args[1], args[0])
	}
	rest := args[2:]
	if len(rest) > 0 && rest[0] == "--" {
		rest = rest[1:]
	}
	rex, err := exec.LookPath("rex")
	if err != nil {
		return err
	}
	// Dup yields an inheritable descriptor. Exec preserves both Baxter's PID
	// and the checkout lease until the actual Rex invocation terminates.
	fd, err := syscall.Dup(int(lease.Fd()))
	if err != nil {
		return err
	}
	defer func() { _ = syscall.Close(fd) }()
	return syscall.Exec(rex, append([]string{"rex", "do", path}, rest...), os.Environ()) // #nosec G204 G702 -- PATH selects Rex and script arguments are passed without a shell.
}

func dispatch(ctx context.Context, args []string) error {
	return runCommand(ctx, rootCommand(), args)
}

func main() {
	if err := dispatch(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "bxtr:", err)
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() > 0 {
			os.Exit(exit.ExitCode())
		}
		os.Exit(1)
	}
}
