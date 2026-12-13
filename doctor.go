package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"bxtr/internal/executable"
	"bxtr/internal/plugins"
	"bxtr/internal/store"
)

// checkup collects the findings of bxtr doctor. Each check reads the
// installation and reports what it found. None of them repairs anything.
type checkup struct {
	app

	warnings, failures int
}

func (c *checkup) ok(format string, args ...any) {
	c.printf("ok    "+format+"\n", args...)
}

func (c *checkup) warn(hint, format string, args ...any) {
	c.warnings++
	c.printf("warn  "+format+"\n      %s\n", append(args, hint)...)
}

func (c *checkup) fail(hint, format string, args ...any) {
	c.failures++
	c.printf("fail  "+format+"\n      %s\n", append(args, hint)...)
}

func (a app) doctor(ctx context.Context) error {
	c := &checkup{app: a}
	c.ok("bxtr %s", buildVersion())
	c.checkProgram("git", "Install Git. Baxter fetches plugins with it.")
	rex := c.checkProgram("rex", "Install Rex and put its rex command on PATH.")
	src, list, declared := c.checkList(ctx)
	loader := c.checkLoaderLine()
	if declared {
		synced := c.checkLock(ctx, list)
		c.checkTools(ctx, list)
		generation, current := c.checkGeneration(src)
		if rex && loader && generation != "" {
			// The checkouts verified above are those of the lock. Load the
			// active generation only if it was built from that lock.
			if synced && current {
				c.checkConfig(ctx, generation)
			}
			c.checkServer(ctx, generation)
		}
	}
	if c.failures > 0 {
		return fmt.Errorf("doctor found %d problem(s) and %d warning(s)", c.failures, c.warnings)
	}
	c.printf("No problems found, %d warning(s).\n", c.warnings)
	return nil
}

func (c *checkup) checkProgram(name, hint string) bool {
	path, err := exec.LookPath(name)
	if err != nil {
		c.fail(hint, "%s is not on PATH", name)
		return false
	}
	c.ok("%s: %s", name, path)
	return true
}

func (c *checkup) checkList(ctx context.Context) ([]byte, []plugins.Plugin, bool) {
	src, list, err := c.readList(ctx)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		c.warn("Run bxtr add OWNER/REPO to declare a plugin.", "no plugin list at %s", c.list)
		return nil, nil, false
	case err != nil:
		c.fail("Fix the plugin list.", "%v", err)
		return nil, nil, false
	}
	c.ok("%d plugin(s) declared in %s", len(list), c.list)
	return src, list, true
}

func (c *checkup) checkLoaderLine() bool {
	config, err := os.ReadFile(c.config)
	if err != nil {
		c.fail("Create the file, then add the line that bxtr init prints.", "cannot read the Rex configuration: %v", err)
		return false
	}
	count := 0
	for line := range strings.Lines(string(config)) {
		if strings.TrimSpace(line) == loaderLine {
			count++
		}
	}
	if count != 1 {
		c.fail("Put the line that bxtr init prints on its own line, exactly once.", "%s contains the Baxter loader line %d times", c.config, count)
		return false
	}
	c.ok("%s contains the Baxter loader line", c.config)
	return true
}

// checkLock compares the declarations with the lock and the lock with the
// checkouts on disk. It reports whether every declaration is installed.
func (c *checkup) checkLock(ctx context.Context, list []plugins.Plugin) bool {
	pins, err := c.store.ReadLock()
	if err != nil {
		c.fail("Restore the lock from your dotfiles, or delete it and run bxtr sync.", "%v", err)
		return false
	}
	synced := true
	for _, p := range list {
		i := slices.IndexFunc(pins, func(pin store.Pin) bool {
			return strings.EqualFold(pin.Source, p.Source) && pin.Kind == p.Kind && pin.Value == p.Ref
		})
		if i < 0 {
			synced = false
			c.fail("Run bxtr sync.", "%s %s %s is not in the lock", p.Source, p.Kind, p.Ref)
			continue
		}
		switch err := c.store.Verify(ctx, pins[i]); {
		case errors.Is(err, store.ErrNoCheckout):
			synced = false
			c.fail("Run bxtr sync.", "%s has no checkout of %s", p.Source, pins[i].Commit)
		case err != nil:
			synced = false
			c.fail("Delete the checkout directory, then run bxtr sync.", "%v", err)
		}
	}
	for _, pin := range pins {
		if !slices.ContainsFunc(list, func(p plugins.Plugin) bool { return strings.EqualFold(p.Source, pin.Source) }) {
			synced = false
			c.warn("Run bxtr sync.", "the lock keeps %s, which is no longer declared", pin.Source)
		}
	}
	if synced {
		c.ok("%d checkout(s) match the commits in %s", len(list), c.store.LockPath)
	}
	return synced
}

func (c *checkup) checkTools(ctx context.Context, list []plugins.Plugin) {
	count := 0
	for _, p := range list {
		count += len(p.Tools)
	}
	if count == 0 {
		return
	}
	if !c.checkProgram("mise", "Install mise. Baxter resolves the declared tools with it.") {
		return
	}
	missing := 0
	for _, p := range list {
		for _, name := range toolNames(p) {
			if _, err := executable.Resolve(ctx, filepath.Dir(c.list), name, p.Tools[name]); err != nil {
				missing++
				c.fail("Run bxtr tools install "+p.Source+".", "%s: tool %s: %v", p.Source, name, err)
			}
		}
	}
	if missing == 0 {
		c.ok("%d declared tool(s) resolve through mise", count)
	}
}

// checkGeneration checks the active generation against the files it was built
// from. It returns its directory, or "", and whether it matches those files.
func (c *checkup) checkGeneration(src []byte) (string, bool) {
	target, err := os.Readlink(c.store.ActivePath())
	if err != nil {
		c.fail("Run bxtr sync.", "no generation is active: %v", err)
		return "", false
	}
	generation := filepath.Join(c.store.Root, target)
	snapshot, err := os.ReadFile(filepath.Join(generation, "plugins.lua")) // #nosec G304 -- A file of the active generation.
	if err != nil {
		c.fail("Run bxtr sync.", "the active generation is incomplete: %v", err)
		return "", false
	}
	pins, err := os.ReadFile(filepath.Join(generation, "pins.json")) // #nosec G304 -- A file of the active generation.
	if err != nil {
		c.fail("Run bxtr sync.", "the active generation is incomplete: %v", err)
		return "", false
	}
	// A missing lock reads as empty and differs from every generation.
	lock, _ := os.ReadFile(c.store.LockPath)
	switch {
	case !bytes.Equal(snapshot, src):
		c.warn("Run bxtr sync.", "%s changed after the last sync", c.list)
	case !bytes.Equal(pins, lock):
		c.warn("Run bxtr sync.", "%s changed after the last sync", c.store.LockPath)
	default:
		c.ok("the active generation %s matches the plugin list and the lock", filepath.Base(generation))
		return generation, true
	}
	return generation, false
}

// checkConfig loads the Rex configuration with the active loader, as a reload would.
func (c *checkup) checkConfig(ctx context.Context, generation string) {
	if err := plugins.Validate(ctx, c.config, loaderLine, filepath.Join(generation, "loader.lua")); err != nil {
		c.fail("Fix the reported error, then run bxtr sync.", "%v", err)
		return
	}
	c.ok("Rex accepts %s with the active generation", c.config)
}

func (c *checkup) checkServer(ctx context.Context, generation string) {
	loaded, err := serverGeneration(ctx)
	switch {
	case err != nil:
		c.warn("Start Rex, or check which server REX_SERVER selects.", "no Rex server answered: %v", err)
	case loaded == "":
		c.warn("Run bxtr sync --reload.", "the running Rex server has not loaded Baxter")
	case loaded != generation+" via "+c.config:
		c.warn("Run bxtr sync --reload, then compare the server's --config and data directory.", "the running Rex server loaded %s", loaded)
	default:
		c.ok("the running Rex server loaded the active generation")
	}
}
