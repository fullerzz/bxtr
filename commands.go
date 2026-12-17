package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"bxtr/internal/executable"
	"bxtr/internal/plugins"
	"bxtr/internal/selfupdate"
	"bxtr/internal/store"
)

// Baxter's own releases, and the workflow that must have built them.
const (
	releaseRepository = "fullerzz/bxtr"
	releaseSigner     = releaseRepository + "/.github/workflows/release.yml"
)

func (a app) listPlugins(ctx context.Context) error {
	_, ps, err := a.readList(ctx)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	branches := make(map[string]store.Pin)
	if slices.ContainsFunc(ps, func(p plugins.Plugin) bool { return p.Kind == "branch" }) {
		pins, err := a.store.ReadLock()
		if err != nil {
			return err
		}
		for _, pin := range pins {
			if pin.Kind == "branch" {
				branches[strings.ToLower(pin.Source)] = pin
			}
		}
	}
	for _, p := range ps {
		revision := p.Ref
		switch p.Kind {
		case "commit":
			revision = p.Ref[:7]
		case "branch":
			revision = "unlocked"
			if pin, ok := branches[strings.ToLower(p.Source)]; ok && pin.Value == p.Ref {
				revision = pin.Commit[:7]
			}
		}
		if _, err := fmt.Fprintln(a.out, p.Source, revision); err != nil {
			return err
		}
	}
	return nil
}

// addition describes the declaration that bxtr add writes. An empty kind
// selects the newest release, and an empty module with no scripts selects
// the module the repository keeps in a conventional place.
type addition struct {
	source, kind, ref, module string
	scripts, tools, signers   map[string]string
	reload                    bool
}

func (a app) add(ctx context.Context, request addition) error {
	if err := os.MkdirAll(filepath.Dir(a.list), 0o755); err != nil { // #nosec G301 -- A configuration directory, like the one the user creates by hand.
		return err
	}
	return a.store.WithLock(func() error {
		original, err := os.ReadFile(a.list)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		src := original
		if original == nil {
			src = []byte("return {\n}\n")
		}
		declared, err := plugins.Parse(ctx, src)
		if err != nil {
			return fmt.Errorf("%s: %w", a.list, err)
		}
		if _, err := selectPlugin(declared, request.source); err == nil {
			return fmt.Errorf("%s is already declared in %s", request.source, a.list)
		}
		plugin, pin, err := a.describe(ctx, request)
		if err != nil {
			return err
		}
		edited, list, err := plugins.Add(ctx, src, plugin)
		if err != nil {
			return a.editError(err, "add the entry that `bxtr entry "+request.source+"` prints")
		}
		plugin = list[len(list)-1]
		a.printf("%s: adding %s %s to %s\n", plugin.Source, plugin.Kind, plugin.Ref, a.list)
		if err := a.installTools(ctx, plugin, toolNames(plugin)); err != nil {
			return err
		}
		lock, err := a.store.ReadLock()
		if err != nil {
			return err
		}
		if err := a.activate(ctx, candidate{
			src: edited, plugins: list, lock: lock, seed: []store.Pin{pin},
			edit: &listEdit{original: original}, reload: request.reload,
		}); err != nil {
			return err
		}
		if plugin.Module != "" {
			// Flags cannot carry Lua code, and most modules do nothing until set up.
			a.printf("Loads %s. If the plugin needs options, add a setup function to its entry and run bxtr sync.\n", plugin.Module)
		}
		return nil
	})
}

// describe completes a request from the repository itself: its newest
// release when no revision is given, and its module when nothing names one.
func (a app) describe(ctx context.Context, request addition) (plugins.Plugin, store.Pin, error) {
	ref := store.Ref{Source: request.source, Kind: request.kind, Value: request.ref}
	if ref.Kind == "" {
		remote, err := store.ListRemote(ctx, request.source)
		if err != nil {
			return plugins.Plugin{}, store.Pin{}, err
		}
		switch tag := remote.LatestTag(); {
		case tag != "":
			ref.Kind, ref.Value = "tag", tag
		case remote.Default != "":
			ref.Kind, ref.Value = "branch", remote.Default
		default:
			return plugins.Plugin{}, store.Pin{}, fmt.Errorf("%s has no release tag and reports no default branch; pass --tag, --branch, or --commit", request.source)
		}
	}
	pins, err := a.store.Resolve(ctx, []store.Ref{ref}, nil, nil)
	if err != nil {
		return plugins.Plugin{}, store.Pin{}, err
	}
	module := request.module
	if module == "" && len(request.scripts) == 0 {
		root, err := a.store.Checkout(ctx, pins[0])
		if err != nil {
			return plugins.Plugin{}, store.Pin{}, err
		}
		if module, err = findModule(root); err != nil {
			return plugins.Plugin{}, store.Pin{}, fmt.Errorf("%s %s %q: %w", ref.Source, ref.Kind, ref.Value, err)
		}
	}
	return plugins.Plugin{
		Source: ref.Source, Kind: ref.Kind, Ref: ref.Value, Module: module,
		Scripts: request.scripts, Tools: request.tools, Signers: request.signers,
	}, pins[0], nil
}

// findModule returns the one init.lua that a checkout keeps at its root or
// in a package directory under lua/.
func findModule(root string) (string, error) {
	var found []string
	if info, err := os.Stat(filepath.Join(root, "init.lua")); err == nil && info.Mode().IsRegular() {
		found = append(found, "init.lua")
	}
	packages, err := os.ReadDir(filepath.Join(root, "lua"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	for _, entry := range packages {
		module := path.Join("lua", entry.Name(), "init.lua")
		if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(module))); err == nil && info.Mode().IsRegular() {
			found = append(found, module)
		}
	}
	switch len(found) {
	case 0:
		return "", errors.New("found no init.lua or lua/*/init.lua; pass --module PATH or --script NAME=PATH")
	case 1:
		return found[0], nil
	}
	return "", fmt.Errorf("found several modules (%s); pass --module PATH", strings.Join(found, ", "))
}

// editError explains how to finish by hand an edit that Baxter refused.
func (a app) editError(err error, manual string) error {
	if errors.Is(err, plugins.ErrNotEditable) {
		return fmt.Errorf("%s: %w; %s, then run bxtr sync", a.list, err, manual)
	}
	return fmt.Errorf("%s: %w", a.list, err)
}

func (a app) remove(ctx context.Context, source string, reload bool) error {
	return a.store.WithLock(func() error {
		original, err := os.ReadFile(a.list)
		if err != nil {
			return err
		}
		edited, list, err := plugins.Remove(ctx, original, source)
		if err != nil {
			return a.editError(err, "delete the entry")
		}
		lock, err := a.store.ReadLock()
		if err != nil {
			return err
		}
		if err := a.activate(ctx, candidate{
			src: edited, plugins: list, lock: lock, edit: &listEdit{original: original}, reload: reload,
		}); err != nil {
			return err
		}
		// The plugin is gone from the list either way. A checkout that a
		// running script or the Rex server still uses stays for bxtr clean.
		if err := a.store.Clean(); err != nil {
			a.printf("Kept the unused checkouts: %v.\n", err)
		}
		return nil
	})
}

// outdated describes what an update would change for one plugin: the commit
// that its declared reference moved to, and a release above its declared tag.
type outdated struct {
	locked, commit, tag string
}

func pending(p plugins.Plugin, lock []store.Pin, remote store.Remote) (outdated, error) {
	var found outdated
	if p.Kind == "commit" {
		return found, nil
	}
	ref := store.Ref{Source: p.Source, Kind: p.Kind, Value: p.Ref}
	head := remote.Commit(ref)
	if head == "" {
		return found, fmt.Errorf("%s: the repository has no %s %q", p.Source, p.Kind, p.Ref)
	}
	for _, pin := range lock {
		if strings.EqualFold(pin.Source, p.Source) && pin.Kind == ref.Kind && pin.Value == ref.Value {
			found.locked = pin.Commit
		}
	}
	if head != found.locked {
		found.commit = head
	}
	if p.Kind == "tag" {
		found.tag = remote.NewerTag(p.Ref)
	}
	return found, nil
}

// checkUpdates reports what bxtr update and bxtr update --latest would
// install. It reads the remotes and changes nothing.
func (a app) checkUpdates(ctx context.Context, selected string) error {
	_, list, err := a.readList(ctx)
	if err != nil {
		return err
	}
	list, err = selectPlugin(list, selected)
	if err != nil {
		return err
	}
	lock, err := a.store.ReadLock()
	if err != nil {
		return err
	}
	commits, tags := 0, 0
	for _, p := range list {
		if p.Kind == "commit" {
			a.printf("%s: fixed at commit %s\n", p.Source, p.Ref)
			continue
		}
		remote, err := store.ListRemote(ctx, p.Source)
		if err != nil {
			return err
		}
		found, err := pending(p, lock, remote)
		if err != nil {
			return err
		}
		switch {
		case found.locked == "":
			a.printf("%s: %s %s is not installed; run bxtr sync\n", p.Source, p.Kind, p.Ref)
		case found.commit != "":
			commits++
			a.printf("%s: %s %s moved: %s -> %s\n", p.Source, p.Kind, p.Ref, found.locked, found.commit)
		case found.tag == "":
			a.printf("%s: up to date\n", p.Source)
		}
		if found.tag != "" {
			tags++
			a.printf("%s: %s is available (declared: %s)\n", p.Source, found.tag, p.Ref)
		}
	}
	suffix := ""
	if selected != "" {
		suffix = " " + selected
	}
	if commits > 0 {
		a.printf("Run bxtr update%s to install %d new commit(s).\n", suffix, commits)
	}
	if tags > 0 {
		a.printf("Run bxtr update --latest%s to move to %d newer release(s).\n", suffix, tags)
	}
	return nil
}

// update resolves moving references again. With latest, it first moves each
// selected tag declaration to the newest release of its repository.
func (a app) update(ctx context.Context, selected string, latest, reload bool) error {
	return a.store.WithLock(func() error {
		src, list, err := a.readList(ctx)
		if err != nil {
			return err
		}
		chosen, err := selectPlugin(list, selected)
		if err != nil {
			return err
		}
		lock, err := a.store.ReadLock()
		if err != nil {
			return err
		}
		next := candidate{src: src, plugins: list, lock: lock, update: &store.Update{Source: selected}, reload: reload}
		var notices []string
		for _, p := range chosen {
			if p.Kind != "tag" {
				continue
			}
			remote, err := store.ListRemote(ctx, p.Source)
			if err != nil {
				return err
			}
			tag := remote.NewerTag(p.Ref)
			if tag == "" {
				continue
			}
			if !latest {
				notices = append(notices, fmt.Sprintf("%s: %s is available (declared: %s); run bxtr update --latest %s", p.Source, tag, p.Ref, p.Source))
				continue
			}
			if next.src, next.plugins, err = plugins.Retag(ctx, next.src, p.Source, tag); err != nil {
				return a.editError(err, fmt.Sprintf("set the tag of %s to %q", p.Source, tag))
			}
			next.edit = &listEdit{original: src}
			a.printf("%s: tag %s -> %s\n", p.Source, p.Ref, tag)
			moved, _ := selectPlugin(next.plugins, p.Source)
			var changed []string
			for _, name := range toolNames(moved[0]) {
				if moved[0].Tools[name] != p.Tools[name] {
					changed = append(changed, name)
				}
			}
			if err := a.installTools(ctx, moved[0], changed); err != nil {
				return err
			}
		}
		if err := a.activate(ctx, next); err != nil {
			return err
		}
		for _, notice := range notices {
			a.printf("%s\n", notice)
		}
		return nil
	})
}

// selfUpdater holds what bxtr self-update works on: the releases to read,
// the provenance check for a downloaded executable, and the installation.
type selfUpdater struct {
	releases selfupdate.Updater
	verify   func(ctx context.Context, digest, version string) error
	// target is the executable to replace, and current is its version.
	target, current string
	// mise is the name mise installed target under, so mise updates it. It
	// is empty if mise didn't install target.
	mise string
}

// miseName matches the line of mise's install metadata that names the tool.
var miseName = regexp.MustCompile(`(?m)^(?:short|requested_as)\s*=\s*"([A-Za-z0-9_.:/@-]+)"\s*$`)

// miseTool returns the name mise installed the executable at target under, or
// "" if mise didn't install it. target is a path with its symbolic links
// resolved. mise puts a metadata file in a directory above each tool it
// installs and records the tool's version, so replacing the executable
// leaves that record wrong. A name that isn't Baxter's marks another tool's
// directory, such as a Go toolchain whose bin directory holds a build.
// https://mise.jdx.dev/dev-tools/self-updating-tools.html#detect-a-mise-install
func miseTool(target string) string {
	for dir := filepath.Dir(target); ; dir = filepath.Dir(dir) {
		for _, file := range []string{".mise.backend.toml", ".mise-install.toml"} {
			metadata, err := os.ReadFile(filepath.Join(dir, file)) // #nosec G304 -- A fixed file name above this executable.
			if err != nil {
				continue
			}
			name := miseName.FindSubmatch(metadata)
			if name == nil || path.Base(strings.ReplaceAll(string(name[1]), ":", "/")) != "bxtr" {
				return ""
			}
			return string(name[1])
		}
		if dir == filepath.Dir(dir) {
			return ""
		}
	}
}

// ownRelease selects Baxter's releases and this executable.
func (a app) ownRelease() (selfUpdater, error) {
	target, err := os.Executable()
	if err != nil {
		return selfUpdater{}, err
	}
	if target, err = filepath.EvalSymlinks(target); err != nil {
		return selfUpdater{}, err
	}
	verify := func(ctx context.Context, digest, version string) error {
		attestations := executable.Attestations{Dir: filepath.Join(a.store.Root, "attestations")}
		return attestations.VerifyDigest(ctx, digest, "github:"+releaseRepository+"@"+version, releaseSigner)
	}
	return selfUpdater{
		releases: selfupdate.Updater{Repository: releaseRepository}, verify: verify,
		target: target, current: buildVersion(), mise: miseTool(target),
	}, nil
}

// selfUpdate replaces the executable with the latest release build. A release
// that attaches no attestation bundle, as a private repository publishes, is
// installed on its checksum with a warning. A release that attaches one must
// verify, and so must any executable that has an attestation. An executable
// that mise installed is left for mise to update.
func (a app) selfUpdate(ctx context.Context, u selfUpdater, check bool) error {
	latest, err := u.releases.Latest(ctx)
	if err != nil {
		return err
	}
	if !selfupdate.Newer(u.current, latest.Version) {
		a.printf("bxtr %s is up to date (latest release: %s).\n", u.current, latest.Version)
		return nil
	}
	if check {
		install := "bxtr self-update"
		if u.mise != "" {
			install = "mise upgrade --bump " + u.mise
		}
		a.printf("bxtr %s is available (installed: %s). Run %s to install it.\n", latest.Version, u.current, install)
		return nil
	}
	if u.mise != "" {
		// --bump also moves a request for one version, which a plain
		// upgrade keeps.
		return fmt.Errorf("mise installed %s; run mise upgrade --bump %s to install bxtr %s", u.target, u.mise, latest.Version)
	}
	staged, digest, err := u.releases.Download(ctx, latest, u.target)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(staged) }()
	switch err := u.verify(ctx, digest, latest.Version); {
	case err == nil:
		a.printf("Verified the build provenance from %s.\n", releaseSigner)
	case errors.Is(err, executable.ErrNoAttestation) && latest.Signed():
		// The release claims a signature that this executable lacks.
		return fmt.Errorf("release %s attaches a signed bundle, but this executable has no build provenance: %w", latest.Version, err)
	case errors.Is(err, executable.ErrNoAttestation):
		a.printf("Warning: release %s has no signed build provenance. Its checksum shows an intact download, not which workflow built it.\n", latest.Version)
	default:
		return fmt.Errorf("release %s failed provenance verification: %w", latest.Version, err)
	}
	if err := selfupdate.Replace(ctx, staged, u.target, latest.Version); err != nil {
		return err
	}
	a.printf("Updated %s from bxtr %s to %s.\n", u.target, u.current, latest.Version)
	return nil
}
