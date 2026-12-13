package plugins

import (
	"bytes"
	"context"
	"fmt"
	"path"
	"regexp"
	"strings"
	"time"

	lua "github.com/yuin/gopher-lua"

	"bxtr/internal/executable"
)

type Plugin struct {
	Source, Kind, Ref, Module string
	Tools, Scripts            map[string]string
	// Signers maps a tool to the GitHub Actions workflow that must attest it.
	Signers map[string]string
}

var (
	sourcePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9_.-]+$`)
	commitPattern = regexp.MustCompile(`^[0-9A-Fa-f]{40}$`)
)

// EntryError reports an invalid declaration by its position in the list.
type EntryError struct {
	Index int
	Err   error
}

func (e *EntryError) Error() string { return fmt.Sprintf("plugins.lua entry %d: %v", e.Index, e.Err) }
func (e *EntryError) Unwrap() error { return e.Err }

// ValidSource accepts GitHub repository slugs suitable for both storage and HTTPS URLs.
func ValidSource(source string) bool {
	if !sourcePattern.MatchString(source) {
		return false
	}
	_, repo, _ := strings.Cut(source, "/")
	return repo != "." && repo != ".."
}

// Parse evaluates the declarations, leaving setup callbacks for Rex.
func Parse(ctx context.Context, contents []byte) ([]Plugin, error) {
	state := lua.NewState(lua.Options{SkipOpenLibs: true})
	defer state.Close()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for name, open := range map[string]lua.LGFunction{
		lua.BaseLibName: lua.OpenBase, lua.TabLibName: lua.OpenTable,
		lua.StringLibName: lua.OpenString, lua.MathLibName: lua.OpenMath,
	} {
		state.Push(state.NewFunction(open))
		state.Push(lua.LString(name))
		state.Call(1, 0)
	}
	for _, name := range []string{"dofile", "loadfile", "print", "collectgarbage"} {
		state.SetGlobal(name, lua.LNil)
	}
	math := state.GetGlobal("math").(*lua.LTable)
	math.RawSetString("random", lua.LNil)
	math.RawSetString("randomseed", lua.LNil)

	chunk, err := state.Load(bytes.NewReader(contents), "@plugins.lua")
	if err != nil {
		return nil, err
	}
	state.Push(chunk)
	state.SetContext(ctx)
	if err := state.PCall(0, 1, nil); err != nil {
		return nil, err
	}
	list, ok := state.Get(-1).(*lua.LTable)
	if !ok {
		return nil, fmt.Errorf("plugins.lua must return an ordered list")
	}
	var length int
	var invalidKey bool
	list.ForEach(func(key, _ lua.LValue) {
		length++
		index, ok := key.(lua.LNumber)
		invalidKey = invalidKey || !ok || index < 1 || index != lua.LNumber(int(index))
	})
	if invalidKey || list.Len() != length {
		return nil, fmt.Errorf("plugins.lua must return an ordered list without holes or extra keys")
	}
	plugins := make([]Plugin, 0, length)
	seen := make(map[string]bool, length)
	for i := 1; i <= length; i++ {
		entry, ok := list.RawGetInt(i).(*lua.LTable)
		if !ok {
			return nil, fmt.Errorf("plugins.lua entry %d must be a table", i)
		}
		plugin, err := parseEntry(entry)
		if err != nil {
			return nil, &EntryError{Index: i, Err: err}
		}
		sourceKey := strings.ToLower(plugin.Source)
		if seen[sourceKey] {
			return nil, &EntryError{Index: i, Err: fmt.Errorf("duplicate source %s", plugin.Source)}
		}
		seen[sourceKey] = true
		plugins = append(plugins, plugin)
	}
	return plugins, nil
}

func parseEntry(entry *lua.LTable) (plugin Plugin, err error) {
	source, ok := entry.RawGetString("source").(lua.LString)
	if !ok || !ValidSource(string(source)) {
		return plugin, fmt.Errorf("source must be a GitHub OWNER/REPO slug")
	}
	plugin.Source = string(source)
	defer func() {
		if err != nil {
			err = fmt.Errorf("%s: %w", plugin.Source, err)
		}
	}()

	for _, kind := range []string{"tag", "branch", "commit"} {
		raw := entry.RawGetString(kind)
		if raw == lua.LNil {
			continue
		}
		ref, ok := raw.(lua.LString)
		if !ok || strings.TrimSpace(string(ref)) == "" || strings.ContainsAny(string(ref), "\x00\r\n") {
			return plugin, fmt.Errorf("%s must be a nonempty revision string", kind)
		}
		if plugin.Kind != "" {
			return plugin, fmt.Errorf("declare exactly one of tag, branch, or commit")
		}
		plugin.Kind, plugin.Ref = kind, string(ref)
	}
	if plugin.Kind == "" {
		return plugin, fmt.Errorf("declare exactly one of tag, branch, or commit")
	}
	if plugin.Kind == "commit" && !commitPattern.MatchString(plugin.Ref) {
		return plugin, fmt.Errorf("commit must be a full 40-digit hexadecimal Git commit")
	}

	if raw := entry.RawGetString("module"); raw != lua.LNil {
		module, ok := raw.(lua.LString)
		if !ok || !validRelativePath(string(module)) {
			return plugin, fmt.Errorf("module %q must be a checkout-relative file path", raw)
		}
		plugin.Module = string(module)
	}
	if setup := entry.RawGetString("setup"); setup != lua.LNil {
		if _, ok := setup.(*lua.LFunction); !ok || plugin.Module == "" {
			return plugin, fmt.Errorf("setup requires a module and must be a function")
		}
	}
	plugin.Scripts, err = stringMap(entry, "scripts")
	if err != nil {
		return plugin, err
	}
	for name, value := range plugin.Scripts {
		if !validRelativePath(value) {
			return plugin, fmt.Errorf("script %q path %q must be a checkout-relative file path", name, value)
		}
	}
	plugin.Tools, err = stringMap(entry, "tools")
	if err != nil {
		return plugin, err
	}
	plugin.Signers, err = stringMap(entry, "signers")
	if err != nil {
		return plugin, err
	}
	for name, signer := range plugin.Signers {
		if _, ok := plugin.Tools[name]; !ok {
			return plugin, fmt.Errorf("signer for %q names no declared tool", name)
		}
		if !executable.ValidSigner(signer) {
			return plugin, fmt.Errorf("signer %q must be OWNER/REPO/.github/workflows/FILE.yml", signer)
		}
	}
	if plugin.Module == "" && len(plugin.Scripts) == 0 {
		return plugin, fmt.Errorf("declare a module or one or more scripts")
	}
	return plugin, nil
}

func stringMap(entry *lua.LTable, field string) (map[string]string, error) {
	raw := entry.RawGetString(field)
	if raw == lua.LNil {
		return nil, nil
	}
	table, ok := raw.(*lua.LTable)
	if !ok {
		return nil, fmt.Errorf("%s must be a table of names to strings", field)
	}
	values := make(map[string]string)
	var err error
	table.ForEach(func(key, value lua.LValue) {
		name, nameOK := key.(lua.LString)
		text, textOK := value.(lua.LString)
		if !nameOK || !textOK || strings.TrimSpace(string(name)) == "" || strings.TrimSpace(string(text)) == "" ||
			strings.ContainsRune(string(name), 0) || strings.ContainsRune(string(text), 0) {
			err = fmt.Errorf("%s must map nonempty string names to nonempty strings", field)
			return
		}
		values[string(name)] = string(text)
	})
	return values, err
}

func validRelativePath(value string) bool {
	if value == "" || path.IsAbs(value) || strings.ContainsRune(value, 0) || path.Clean(value) == "." {
		return false
	}
	for part := range strings.SplitSeq(value, "/") {
		if part == ".." {
			return false
		}
	}
	return true
}
