package plugins

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Validate checks the installed loader at its insertion point in the selected
// config. Rex roots require at the selected path, even if init.lua is a symlink.
func Validate(configPath, loaderLine, candidateLoader string) error {
	configPath, err := filepath.Abs(configPath)
	if err != nil {
		return err
	}
	config, err := os.ReadFile(configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("Rex config %s is missing; use bxtr init to get the loader line", configPath)
		}
		return fmt.Errorf("read Rex config %s: %w", configPath, err)
	}
	lines := strings.Split(string(config), "\n")
	index := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == loaderLine {
			if index >= 0 {
				return fmt.Errorf("%s contains the Baxter loader line more than once", configPath)
			}
			index = i
		}
	}
	if index < 0 {
		return fmt.Errorf("%s is missing the Baxter loader line; use bxtr init to print it", configPath)
	}
	candidateLoader, err = filepath.Abs(candidateLoader)
	if err != nil {
		return err
	}
	wrapper, err := os.CreateTemp(filepath.Dir(candidateLoader), ".bxtr-check-*.lua")
	if err != nil {
		return fmt.Errorf("stage Rex config check: %w", err)
	}
	defer os.Remove(wrapper.Name())
	// The wrapper catches loader lines in Lua comments or branches that never
	// execute without changing the selected config's source name or line numbers.
	flag := luaQuote(filepath.Base(wrapper.Name()))
	lines[index] = InitLine(candidateLoader) + "; _G[" + flag + "] = true"
	// Rex roots package.path at the config argument. Restore its entries using
	// the selected path's directory before running the substituted config.
	dir := filepath.Dir(configPath)
	imports := filepath.Join(dir, "?.lua") + ";" + filepath.Join(dir, "?", "init.lua")
	contents := "package.path = " + luaQuote(imports) + "\n" +
		"assert(loadstring(" + luaQuote(strings.Join(lines, "\n")) + ", " + luaQuote(configPath) + "))()\n" +
		"assert(_G[" + flag + "], 'Baxter loader line did not run')\n"
	if _, err = wrapper.WriteString(contents); err != nil {
		wrapper.Close()
		return fmt.Errorf("write staged Rex config wrapper: %w", err)
	}
	if err = wrapper.Close(); err != nil {
		return fmt.Errorf("close staged Rex config wrapper: %w", err)
	}

	cmd := exec.Command("rex", "--autostart=false", "config", "check", wrapper.Name(), "--json")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err == nil {
		return nil
	}
	var report struct {
		Diagnostics []struct {
			Severity, Source, Message string
		}
	}
	var details []string
	locations := strings.NewReplacer(wrapper.Name(), configPath, filepath.Base(wrapper.Name()), filepath.Base(configPath))
	if json.Unmarshal(output, &report) == nil {
		for _, diagnostic := range report.Diagnostics {
			if diagnostic.Severity == "error" {
				message := diagnostic.Message
				if diagnostic.Source != "" {
					message = diagnostic.Source + ": " + message
				}
				details = append(details, locations.Replace(message))
			}
		}
	}
	if len(details) == 0 {
		if message := strings.TrimSpace(stderr.String()); message != "" {
			return fmt.Errorf("Rex config check for %s: %s", configPath, locations.Replace(message))
		}
		return fmt.Errorf("Rex config check for %s: %w", configPath, err)
	}
	return fmt.Errorf("Rex config check for %s:\n%s", configPath, strings.Join(details, "\n"))
}
