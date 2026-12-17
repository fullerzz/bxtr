package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"bxtr/internal/revision"
)

// Store holds machine-local state and the path of the portable revision lock.
type Store struct {
	Root     string
	LockPath string
}

type lockfile struct {
	Version int   `json:"version"`
	Plugins []Pin `json:"plugins"`
}

type transaction struct {
	Previous string `json:"previous"`
	Next     string `json:"next"`
	LockPath string `json:"lock_path"`
	OldLock  []byte `json:"old_lock"`
	NewLock  []byte `json:"new_lock"`
	Root     string `json:"root,omitempty"`
}

const generationPrefix = "generation-"

func (s Store) generations() string { return filepath.Join(s.Root, "generations") }
func (s Store) journal() string     { return filepath.Join(s.Root, "transaction.json") }

func sharedJournal(lockPath string) string { return lockPath + ".bxtr-transaction" }

// ActivePath names the stable link to the installed generation.
func (s Store) ActivePath() string { return filepath.Join(s.Root, "active") }

// LoaderPath names the stable entry point used by Rex.
func (s Store) LoaderPath() string { return filepath.Join(s.ActivePath(), "loader.lua") }

// WithLock serializes state changes and repairs an interrupted activation first.
func (s Store) WithLock(run func() error) error {
	if err := os.MkdirAll(s.Root, 0o755); err != nil { // #nosec G301 -- Preserve state directory traversal permissions. Lock files use mode 0600.
		return err
	}
	runLocal := func() error {
		return withFileLock(filepath.Join(s.Root, "state.lock"), syscall.LOCK_EX, func() error {
			if err := s.recover(); err != nil {
				return fmt.Errorf("recover installation: %w", err)
			}
			return run()
		})
	}
	if s.LockPath == "" {
		return runLocal()
	}
	lockPath, err := lockDestination(s.LockPath)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Dir(lockPath)); os.IsNotExist(err) {
		// Clean can run before the configuration directory exists.
		return runLocal()
	}
	return withFileLock(lockPath+".bxtr-lock", syscall.LOCK_EX, func() error {
		if err := recoverShared(lockPath, true); err != nil {
			return fmt.Errorf("recover installation: %w", err)
		}
		return runLocal()
	})
}

func withFileLock(path string, mode int, run func() error) error {
	file, err := lockFile(path, mode)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	return run()
}

func lockFile(path string, mode int) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- Callers derive the lock path from the store or resolved lock destination.
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(file.Fd()), mode)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

// ReadLock loads an existing portable revision lock, if present.
func (s Store) ReadLock() ([]Pin, error) {
	pins, err := readPins(s.LockPath)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read lock %s: %w", s.LockPath, err)
	}
	return pins, nil
}

func readPins(path string) ([]Pin, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- Read the configured lock or a managed generation pins file.
	if err != nil {
		return nil, err
	}
	var lock lockfile
	if err := json.Unmarshal(data, &lock); err != nil {
		return nil, err
	}
	if lock.Version != 1 || lock.Plugins == nil {
		return nil, fmt.Errorf("expected a version 1 lock with a plugins array")
	}
	if err := validatePins(lock.Plugins); err != nil {
		return nil, err
	}
	return lock.Plugins, nil
}

func validatePins(pins []Pin) error {
	seen := make(map[string]bool)
	for _, pin := range pins {
		if err := validatePin(pin); err != nil {
			return err
		}
		key := strings.ToLower(pin.Source)
		if seen[key] {
			return fmt.Errorf("duplicate lock entry %q", pin.Source)
		}
		seen[key] = true
	}
	return nil
}

func validatePin(pin Pin) error {
	if !revision.ValidSource(pin.Source) || !revision.ValidCommit(pin.Commit) || pin.Commit != strings.ToLower(pin.Commit) {
		return fmt.Errorf("invalid lock entry for %q at %q", pin.Source, pin.Commit)
	}
	if err := revision.Validate(pin.Kind, pin.Value); err != nil {
		return fmt.Errorf("invalid lock entry for %q: %w", pin.Source, err)
	}
	if pin.Kind == "commit" && !strings.EqualFold(pin.Value, pin.Commit) {
		return fmt.Errorf("%s: locked commit %s disagrees with declared commit %s", pin.Source, pin.Commit, pin.Value)
	}
	return nil
}

// NewGeneration allocates the candidate directory under the store root.
func (s Store) NewGeneration() (string, error) {
	if err := os.MkdirAll(s.generations(), 0o755); err != nil { // #nosec G301 -- Preserve generation parent permissions. Each generation uses MkdirTemp.
		return "", err
	}
	return os.MkdirTemp(s.generations(), generationPrefix)
}

func validGeneration(name string) bool {
	return name == filepath.Base(name) && strings.HasPrefix(name, generationPrefix)
}

func generationLink(path string) (string, error) {
	target, err := os.Readlink(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	name := filepath.Base(target)
	if !validGeneration(name) || target != filepath.Join("generations", name) {
		return "", fmt.Errorf("invalid generation link %s", path)
	}
	return name, nil
}

// Activate commits a validated candidate under WithLock. Once the active link
// has switched, the caller must keep the new declaration even on a later error.
func (s Store) Activate(generation string, pins []Pin) (committed bool, err error) {
	return s.activate(generation, pins, s.activationIO())
}

// These are the durable operations in publication order. Recovery always
// uses the real filesystem, including after a failed publication.
type activationIO struct {
	write  func(string, []byte, os.FileMode) error
	rename func(string, string) error
	sync   func(string) error
	remove func(string) error
}

func (s Store) activationIO() activationIO {
	return activationIO{writeIfChanged, s.renameGenerationLink, syncPath, removeIfPresent}
}

func (s Store) activate(generation string, pins []Pin, ops activationIO) (bool, error) {
	name := filepath.Base(generation)
	if !validGeneration(name) || filepath.Clean(generation) != filepath.Join(s.generations(), name) {
		return false, fmt.Errorf("invalid candidate generation %q", generation)
	}
	if _, err := SafeFile(generation, "loader.lua"); err != nil {
		return false, fmt.Errorf("candidate loader: %w", err)
	}
	if err := validatePins(pins); err != nil {
		return false, err
	}
	data, err := json.MarshalIndent(lockfile{Version: 1, Plugins: append([]Pin{}, pins...)}, "", "  ")
	if err != nil {
		return false, err
	}
	data = append(data, '\n')
	if err := writeIfChanged(filepath.Join(generation, "pins.json"), data, 0o644); err != nil {
		return false, err
	}
	if err := syncGeneration(generation); err != nil {
		return false, fmt.Errorf("sync candidate generation: %w", err)
	}
	for _, dir := range []string{s.generations(), s.Root, filepath.Dir(s.Root)} {
		if err := syncPath(dir); err != nil {
			return false, fmt.Errorf("sync generation parent %s: %w", dir, err)
		}
	}
	previous, err := generationLink(s.ActivePath())
	if err != nil {
		return false, err
	}
	lockPath, err := lockDestination(s.LockPath)
	if err != nil {
		return false, err
	}
	oldLock, err := os.ReadFile(lockPath) // #nosec G304 -- Read the resolved lock destination to preserve rollback data.
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	root, err := filepath.Abs(s.Root)
	if err != nil {
		return false, err
	}
	journal, err := json.Marshal(transaction{
		Previous: previous, Next: name, LockPath: lockPath, OldLock: oldLock, NewLock: data, Root: root,
	})
	if err != nil {
		return false, err
	}
	path := sharedJournal(lockPath)
	if err := ops.write(path, journal, 0o600); err != nil {
		return false, err
	}
	if err := ops.write(lockPath, data, 0o644); err != nil {
		return false, errors.Join(fmt.Errorf("write lock %s: %w", lockPath, err), recoverShared(lockPath, false))
	}
	if err := ops.rename("active", name); err != nil {
		return false, errors.Join(err, recoverShared(lockPath, false))
	}
	if err := ops.sync(s.Root); err != nil {
		return true, errors.Join(err, recoverShared(lockPath, false))
	}
	return true, ops.remove(path)
}

func syncGeneration(path string) error {
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		file := filepath.Join(path, entry.Name())
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unexpected candidate file %s", file)
		}
		if err := syncPath(file); err != nil {
			return err
		}
	}
	return syncPath(path)
}

func (s Store) recover() error {
	tx, err := readTransaction(s.journal())
	if err != nil || tx == nil {
		return err
	}
	// A legacy journal was local to its store, so another store could
	// already have committed different pins to the same destination.
	active, err := generationLink(s.ActivePath())
	if err != nil {
		return err
	}
	if active == tx.Next {
		return removeIfPresent(s.journal())
	}
	current, err := os.ReadFile(tx.LockPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if !bytes.Equal(current, tx.NewLock) {
		return removeIfPresent(s.journal())
	}
	return s.restoreTransaction(s.journal(), *tx)
}

func recoverShared(lockPath string, lockRoot bool) error {
	path := sharedJournal(lockPath)
	tx, err := readTransaction(path)
	if err != nil || tx == nil {
		return err
	}
	if !filepath.IsAbs(tx.Root) {
		return fmt.Errorf("invalid shared transaction paths")
	}
	tx.LockPath = lockPath
	s := Store{Root: tx.Root}
	restore := func() error { return s.restoreTransaction(path, *tx) }
	if lockRoot {
		return withFileLock(filepath.Join(s.Root, "state.lock"), syscall.LOCK_EX, restore)
	}
	return restore()
}

func readTransaction(path string) (*transaction, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- Callers pass the local or shared journal path.
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var tx transaction
	if err := json.Unmarshal(data, &tx); err != nil {
		return nil, err
	}
	if !validGeneration(tx.Next) || (tx.Previous != "" && !validGeneration(tx.Previous)) {
		return nil, fmt.Errorf("invalid transaction generation")
	}
	return &tx, nil
}

func (s Store) restoreTransaction(path string, tx transaction) error {
	active, err := generationLink(s.ActivePath())
	if err != nil {
		return err
	}
	switch active {
	case tx.Next:
		if err := writeIfChanged(tx.LockPath, tx.NewLock, 0o644); err != nil {
			return err
		}
	case tx.Previous:
		if tx.OldLock == nil {
			if err := removeIfPresent(tx.LockPath); err != nil {
				return err
			}
		} else if err := writeIfChanged(tx.LockPath, tx.OldLock, 0o644); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unexpected active generation %q", active)
	}
	if err := syncPath(s.Root); err != nil {
		return err
	}
	if err := syncPath(filepath.Dir(tx.LockPath)); err != nil {
		return err
	}
	return removeIfPresent(path)
}

// Clean removes managed checkouts unused by the active and last live generations.
func (s Store) Clean() error {
	err := withFileLock(s.checkoutLockPath(), syscall.LOCK_EX|syscall.LOCK_NB, s.cleanUnused)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return fmt.Errorf("a plugin script is running; retry clean after it exits")
	}
	return err
}

// During a script run, updates may activate new checkouts. Only cleanup must
// wait for Rex to finish using files from the original checkout.
func (s Store) WithScriptLease(run func(*os.File) error) error {
	file, err := lockFile(s.checkoutLockPath(), syscall.LOCK_SH)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	return run(file)
}

func (s Store) checkoutLockPath() string {
	return filepath.Join(s.Root, "scripts.lock")
}

func (s Store) cleanUnused() error {
	keepGenerations := make(map[string]bool)
	keepCheckouts := make(map[string]bool)
	for _, link := range []string{"active", "live", "previous"} {
		name, err := generationLink(filepath.Join(s.Root, link))
		if err != nil {
			return err
		}
		if name == "" {
			continue
		}
		keepGenerations[name] = true
		pins, err := readPins(filepath.Join(s.generations(), name, "pins.json"))
		if err != nil {
			return fmt.Errorf("read %s generation pins: %w", link, err)
		}
		for _, pin := range pins {
			keepCheckouts[s.checkoutPath(pin)] = true
		}
	}
	if err := removeUnused(s.generations(), func(name string) bool {
		return validGeneration(name) && !keepGenerations[name]
	}); err != nil {
		return err
	}
	root := filepath.Join(s.Root, "checkouts")
	if err := removeUnused(root, func(name string) bool { return strings.HasPrefix(name, ".fetch-") }); err != nil {
		return err
	}
	owners, err := readDir(root)
	if err != nil {
		return err
	}
	for _, owner := range owners {
		if !owner.IsDir() {
			continue
		}
		repos, err := readDir(filepath.Join(root, owner.Name()))
		if err != nil {
			return err
		}
		for _, repo := range repos {
			if !repo.IsDir() || !revision.ValidSource(owner.Name()+"/"+repo.Name()) {
				continue
			}
			dir := filepath.Join(root, owner.Name(), repo.Name())
			if err := removeUnused(dir, func(name string) bool {
				return revision.ValidCommit(name) && !keepCheckouts[filepath.Join(dir, name)]
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func readDir(path string) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return entries, err
}

func removeUnused(dir string, remove func(string) bool) error {
	entries, err := readDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() && remove(entry.Name()) {
			if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s Store) setGenerationLink(link, name string) error {
	if name == "" {
		return removeIfPresent(filepath.Join(s.Root, link))
	}
	if err := s.renameGenerationLink(link, name); err != nil {
		return err
	}
	return syncPath(s.Root)
}

func (s Store) renameGenerationLink(link, name string) error {
	dest := filepath.Join(s.Root, link)
	stage, err := os.MkdirTemp(s.Root, ".link-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	temp := filepath.Join(stage, "link")
	if err := os.Symlink(filepath.Join("generations", name), temp); err != nil {
		return err
	}
	return os.Rename(temp, dest)
}

func lockDestination(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	for range 40 {
		dir, err := filepath.EvalSymlinks(filepath.Dir(path))
		if os.IsNotExist(err) {
			return path, nil
		}
		if err != nil {
			return "", err
		}
		path = filepath.Join(dir, filepath.Base(path))
		target, err := os.Readlink(path)
		if err != nil {
			if os.IsNotExist(err) || errors.Is(err, syscall.EINVAL) {
				return path, nil
			}
			return "", err
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		path = target
	}
	return "", fmt.Errorf("too many symlinks resolving lock %s", path)
}

func writeIfChanged(path string, data []byte, mode os.FileMode) error {
	current, err := os.ReadFile(path) // #nosec G304 -- Read the managed destination before replacing it atomically.
	if err == nil {
		if bytes.Equal(current, data) {
			return nil
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}
	dir := filepath.Dir(path)
	file, err := os.CreateTemp(dir, ".bxtr-")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	defer func() { _ = file.Close() }()
	if err := file.Chmod(mode); err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	return syncPath(dir)
}

func removeIfPresent(path string) error {
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return syncPath(filepath.Dir(path))
}

func syncPath(path string) error {
	file, err := os.Open(path) // #nosec G304 -- Sync a managed file or directory after a state change.
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	return file.Sync()
}

// FinishActivation records the active generation after Rex confirms it loaded.
func (s Store) FinishActivation() error {
	active, err := generationLink(s.ActivePath())
	if err != nil {
		return err
	}
	if active == "" {
		return fmt.Errorf("no active generation to confirm")
	}
	if err := s.setGenerationLink("live", active); err != nil {
		return err
	}
	return s.setGenerationLink("previous", "")
}

// WriteFile atomically replaces the file that path names. Like the lock, a
// symlinked path keeps its link and changes the file it resolves to.
func WriteFile(path string, data []byte) error {
	dest, err := lockDestination(path)
	if err != nil {
		return err
	}
	return writeIfChanged(dest, data, 0o644)
}
