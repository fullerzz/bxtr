package executable

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveAndInstall(t *testing.T) {
	const exact = "github:owner/leaf@0.21.0"
	for _, spec := range []string{exact, Active} {
		t.Run(spec, func(t *testing.T) {
			dir, binary := fakeMise(t, `{"github:owner/leaf":[{}]}`)
			if _, err := Resolve(t.Context(), dir, "leaf", spec); err == nil {
				t.Fatal("Resolve succeeded before installation")
			}
			if _, err := os.Stat(binary); !os.IsNotExist(err) {
				t.Fatalf("Resolve changed the installed state: %v", err)
			}
			if err := Install(t.Context(), dir, "leaf", spec); err != nil {
				t.Fatal(err)
			}
			got, err := Resolve(t.Context(), dir, "leaf", spec)
			if err != nil || got != binary {
				t.Fatalf("Resolve = %q, %v; want %q", got, err, binary)
			}
			if err := Install(t.Context(), dir, "leaf", spec); err != nil {
				t.Fatalf("second Install: %v", err)
			}
		})
	}
}

func TestInstallRejectsUnidentifiedProviderAndFloatingVersion(t *testing.T) {
	for _, test := range []struct {
		name       string
		configured string
		spec       string
		message    string
	}{
		{"unconfigured", `{"github:owner/other":[{}]}`, Active, "no configured mise provider"},
		{"ambiguous", `{"github:owner/leaf":[{}],"aqua:another/leaf":[{}]}`, Active, "multiple configured mise providers"},
		{"floating", `{}`, "github:owner/leaf@0.21", "specify the exact version"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir, binary := fakeMise(t, test.configured)
			if err := Install(t.Context(), dir, "leaf", test.spec); err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("Install = %v; want %q", err, test.message)
			}
			if _, err := os.Stat(binary); !os.IsNotExist(err) {
				t.Fatalf("Install changed the installed state: %v", err)
			}
		})
	}
}

func TestResolveAndInstallRejectMutableSelectors(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, version := range []string{
		"path:/opt/bin", "path:/opt/node@24", "ref:main", "tag:v1",
		"branch:main", "rev:HEAD", "prefix:1.0", "sub-1:latest", "latest", "system",
	} {
		t.Run(version, func(t *testing.T) {
			spec := "npm:@scope/leaf@" + version
			_, resolveErr := Resolve(t.Context(), ".", "leaf", spec)
			for _, err := range []error{resolveErr, Install(t.Context(), ".", "leaf", spec)} {
				if err == nil || !strings.Contains(err.Error(), "must use an exact release version") {
					t.Errorf("mutable spec %q should fail before invoking mise, got %v", spec, err)
				}
			}
		})
	}
}

func fakeMise(t *testing.T, config string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	listDir := filepath.Join(dir, "list directory")
	if err := os.Mkdir(listDir, 0700); err != nil {
		t.Fatal(err)
	}
	// The fixture checks that every subprocess uses the list directory.
	script := `#!/bin/sh
[ "$PWD" -ef "$BXTR_TEST_CONFIG_DIR" ] || exit 90
case "$1" in
	which)
		[ -x "$BXTR_TEST_BINARY" ] || exit 1
		if [ "$2" = "--version" ]; then
			[ "$3" = "--tool=github:owner/leaf@0.21.0" ] || exit 91
			printf '0.21.0\n'
		else
			case "$2" in
				--|--tool=github:owner/leaf@0.21.0) ;;
				*) exit 92 ;;
			esac
			printf '%s\n' "$BXTR_TEST_BINARY"
		fi
		;;
	ls) printf '%s\n' "$BXTR_TEST_CONFIGURED" ;;
	latest) printf '0.21.0\n' ;;
	install)
		case "$3" in
			github:owner/leaf|github:owner/leaf@0.21.0) ;;
			*) exit 93 ;;
		esac
		[ ! -e "$BXTR_TEST_BINARY" ] || exit 94
		printf '#!/bin/sh\n' > "$BXTR_TEST_BINARY"
		/bin/chmod +x "$BXTR_TEST_BINARY"
		;;
	*) exit 95 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "mise"), []byte(script), 0700); err != nil { // #nosec G306 -- The fake mise must be executable by the test process.
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "installed leaf")
	t.Setenv("PATH", dir)
	t.Setenv("BXTR_TEST_CONFIG_DIR", listDir)
	t.Setenv("BXTR_TEST_BINARY", binary)
	t.Setenv("BXTR_TEST_CONFIGURED", config)
	return listDir, binary
}
