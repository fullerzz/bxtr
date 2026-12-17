package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var publicationSteps = []string{"journal", "lock", "rename", "sync", "remove", "success"}

func TestActivationFaults(t *testing.T) {
	for _, initial := range []string{"empty", "confirmed"} {
		for _, step := range publicationSteps {
			t.Run(initial+"/"+step, func(t *testing.T) {
				steps := []string{step}
				if initial == "confirmed" {
					steps = []string{"success", "confirm", step}
				}
				replayActivation(t, steps)
			})
		}
	}
}

func FuzzActivationSequence(f *testing.F) {
	f.Add([]byte{5, 6, 0, 1, 2, 3, 4, 6})
	f.Add([]byte{4, 2, 6, 3, 1})
	f.Fuzz(func(t *testing.T, actions []byte) {
		if len(actions) > 8 {
			return
		}
		steps := make([]string, len(actions))
		for i, action := range actions {
			index := int(action) % (len(publicationSteps) + 1)
			if index == len(publicationSteps) {
				steps[i] = "confirm"
			} else {
				steps[i] = publicationSteps[index]
			}
		}
		replayActivation(t, steps)
	})
}

// The model tracks only what the user installed and what Rex confirmed.
// It derives the expected result from the fault, independently of the journal.
func replayActivation(t *testing.T, steps []string) {
	t.Helper()
	root := t.TempDir()
	s := Store{Root: filepath.Join(root, "state"), LockPath: filepath.Join(root, "plugins.lock")}
	var live, active string
	var expected []Pin
	for i, step := range steps {
		err := s.WithLock(func() error {
			if step == "confirm" {
				if active == "" {
					return nil
				}
				live = active
				return s.FinishActivation()
			}
			next := makeGeneration(t, s, step)
			pins := []Pin{{Ref{"owner/repo", "branch", "main"}, fmt.Sprintf("%040x", i+1)}}
			committed := step == "sync" || step == "remove" || step == "success"
			if committed {
				active, expected = next, pins
			}
			ops, fault := injectFault(s, step)
			got, err := s.activate(next, pins, ops)
			if got != committed || !errors.Is(err, fault) {
				t.Fatalf("Activate = (%v, %v), expected committed=%v after %v", got, err, committed, steps[:i+1])
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		// A second recovery and cleanup must leave the same state.
		for range 2 {
			if err := s.WithLock(func() error {
				if err := s.Clean(); err != nil {
					return err
				}
				checkInstallation(t, s, active, live, expected)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func injectFault(s Store, step string) (activationIO, error) {
	ops := s.activationIO()
	fault := errors.New("injected failure at " + step)
	switch step {
	case "journal", "lock":
		ops.write = func(path string, data []byte, mode os.FileMode) error {
			// A directory sync can fail after the file has already been replaced.
			if err := writeIfChanged(path, data, mode); err != nil {
				return err
			}
			journal := strings.HasSuffix(path, ".bxtr-transaction")
			if (step == "journal" && journal) || (step == "lock" && !journal) {
				return fault
			}
			return nil
		}
	case "rename":
		ops.rename = func(string, string) error { return fault }
	case "sync":
		ops.sync = func(string) error { return fault }
	case "remove":
		ops.remove = func(string) error { return fault }
	case "success":
		return ops, nil
	}
	return ops, fault
}

func checkInstallation(t *testing.T, s Store, active, live string, want []Pin) {
	t.Helper()
	for link, path := range map[string]string{"active": active, "live": live} {
		name, err := generationLink(filepath.Join(s.Root, link))
		if err != nil || (path == "" && name != "") || (path != "" && name != filepath.Base(path)) {
			t.Fatalf("%s = %q, %v, expected %q", link, name, err, path)
		}
		if path != "" {
			if _, err := os.Stat(filepath.Join(path, "loader.lua")); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := os.Stat(sharedJournal(s.LockPath)); !os.IsNotExist(err) {
		t.Fatalf("journal after recovery: %v", err)
	}
	if active == "" {
		if _, err := os.Stat(s.LockPath); !os.IsNotExist(err) {
			t.Fatalf("unexpected lock: %v", err)
		}
		return
	}
	pins, err := s.ReadLock()
	if err != nil || !slices.Equal(pins, want) || mustRead(t, s.LockPath) != mustRead(t, filepath.Join(active, "pins.json")) {
		t.Fatalf("pins = %v, %v, expected %v", pins, err, want)
	}
}
