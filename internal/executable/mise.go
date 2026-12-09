// Package executable resolves tools managed by mise for a Baxter plugin list.
package executable

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

const Active = "active"

// Resolve returns the installed executable path from the plugin list's directory.
func Resolve(ctx context.Context, dir, name, spec string) (string, error) {
	version, err := validateSpec(name, spec)
	if err != nil {
		return "", err
	}
	binary, err := which(ctx, dir, name, spec, version)
	if err != nil && spec == Active {
		if _, providerErr := configuredProvider(ctx, dir, name); providerErr != nil {
			return "", fmt.Errorf("%w (mise lookup: %w)", providerErr, err)
		}
	}
	return binary, err
}

// Install provisions a missing executable and verifies that mise can resolve it.
func Install(ctx context.Context, dir, name, spec string) error {
	version, err := validateSpec(name, spec)
	if err != nil {
		return err
	}
	if _, err := which(ctx, dir, name, spec, version); err == nil {
		return nil
	}

	target := spec
	if spec == Active {
		target, err = configuredProvider(ctx, dir, name)
		if err != nil {
			return err
		}
	} else {
		selected, err := mise(ctx, dir, "latest", "--", spec)
		if err != nil {
			return err
		}
		if err := requireVersion(spec, version, selected); err != nil {
			return err
		}
	}
	if _, err := mise(ctx, dir, "install", "--", target); err != nil {
		return err
	}
	_, err = which(ctx, dir, name, spec, version)
	return err
}

func validateSpec(name, spec string) (string, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00\r\n") {
		return "", fmt.Errorf("invalid executable name %q", name)
	}
	if spec == Active {
		return "", nil
	}
	// Scoped npm packages can contain an @ in their tool name.
	separator := strings.IndexByte(spec, '@')
	if separator == 0 || (separator > 0 && spec[separator-1] == ':') {
		if next := strings.IndexByte(spec[separator+1:], '@'); next >= 0 {
			separator += next + 1
		} else {
			separator = -1
		}
	}
	if separator < 1 {
		return "", fmt.Errorf("tool spec %q must use tool@exact-version or %q", spec, Active)
	}
	tool, version := spec[:separator], spec[separator+1:]
	if strings.HasPrefix(tool, "-") || version == "" ||
		strings.ContainsAny(spec, " \t\r\n\x00") {
		return "", fmt.Errorf("tool spec %q must use tool@exact-version or %q", spec, Active)
	}
	if strings.ContainsAny(version, ":@") || version == "latest" || version == "system" {
		return "", fmt.Errorf("mise spec %q must use an exact release version or %q", spec, Active)
	}
	return version, nil
}

func which(ctx context.Context, dir, name, spec, expectedVersion string) (string, error) {
	args := []string{"which"}
	if spec != Active {
		args = append(args, "--tool="+spec)
	}
	args = append(args, "--", name)
	binary, err := mise(ctx, dir, args...)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(binary) {
		return "", fmt.Errorf("mise returned a non-absolute executable path %q", binary)
	}
	info, err := os.Stat(binary)
	if err != nil {
		return "", fmt.Errorf("checking mise executable %q: %w", binary, err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return "", fmt.Errorf("mise path %q is not an executable file", binary)
	}
	if expectedVersion != "" {
		selected, err := mise(ctx, dir, append([]string{"which", "--version"}, args[1:]...)...)
		if err != nil {
			return "", err
		}
		if err := requireVersion(spec, expectedVersion, selected); err != nil {
			return "", err
		}
	}
	return binary, nil
}

func requireVersion(spec, expected, selected string) error {
	if strings.TrimPrefix(selected, "v") != strings.TrimPrefix(expected, "v") {
		return fmt.Errorf("mise spec %q resolved to %q; specify the exact version", spec, selected)
	}
	return nil
}

func configuredProvider(ctx context.Context, dir, name string) (string, error) {
	output, err := mise(ctx, dir, "ls", "--current", "--json")
	if err != nil {
		return "", err
	}
	var configured map[string][]json.RawMessage
	if err := json.Unmarshal([]byte(output), &configured); err != nil {
		return "", fmt.Errorf("reading configured mise tools: %w", err)
	}
	var matches []string
	for tool, versions := range configured {
		packageName := tool
		if _, backendPackage, ok := strings.Cut(tool, ":"); ok {
			packageName = backendPackage
		}
		if len(versions) != 0 && filepath.Base(packageName) == name {
			matches = append(matches, tool)
		}
	}
	slices.Sort(matches)
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("no configured mise provider for %q in %q; configure its tool there or declare tool@exact-version", name, dir)
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("multiple configured mise providers for %q (%s); declare tool@exact-version", name, strings.Join(matches, ", "))
	}
}

func mise(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "mise", args...) // #nosec G204 -- Invoke mise directly with structured arguments.
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if diagnostic := strings.TrimSpace(stderr.String()); diagnostic != "" {
			return "", fmt.Errorf("mise %s: %w: %s", strings.Join(args, " "), err, diagnostic)
		}
		return "", fmt.Errorf("mise %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}
