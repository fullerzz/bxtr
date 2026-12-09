package plugins

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

const GenerationAction = "bxtr_generation"

type Installed struct {
	Plugin Plugin
	Root   string
	Tools  map[string]string
}

func InitLine(activeLoader string) string {
	return "dofile(" + luaQuote(activeLoader) + ")"
}

// Render loads the exact snapshot parsed during sync, preserving setup closures.
func Render(snapshot string, installed []Installed) ([]byte, error) {
	if !filepath.IsAbs(snapshot) {
		return nil, fmt.Errorf("declaration snapshot path must be absolute: %q", snapshot)
	}
	var code strings.Builder
	fmt.Fprintf(&code, "local declarations = dofile(%s)\n", luaQuote(snapshot))
	code.WriteString("local installed = {\n")
	for _, item := range installed {
		plugin := item.Plugin
		if !filepath.IsAbs(item.Root) {
			return nil, fmt.Errorf("%s: checkout path must be absolute: %q", plugin.Source, item.Root)
		}
		module := ""
		importPath := ""
		if plugin.Module != "" {
			if !validRelativePath(plugin.Module) {
				return nil, fmt.Errorf("%s: invalid module path %q", plugin.Source, plugin.Module)
			}
			module = filepath.Join(item.Root, filepath.FromSlash(plugin.Module))
			directories := []string{filepath.Dir(module), filepath.Join(item.Root, "lua"), item.Root}
			seen := map[string]bool{}
			for _, dir := range directories {
				if seen[dir] {
					continue
				}
				if strings.ContainsAny(dir, "?;") {
					return nil, fmt.Errorf("%s: cannot use Rex package.path with checkout directory %q containing ? or ;", plugin.Source, dir)
				}
				seen[dir] = true
				importPath += dir + "/?.lua;" + dir + "/?/init.lua;"
			}
		}
		fmt.Fprintf(&code, "  { source = %s, module = %s, imports = %s, tools = {", luaQuote(plugin.Source), luaQuote(module), luaQuote(importPath))
		keys := make([]string, 0, len(item.Tools))
		for key := range item.Tools {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		for _, key := range keys {
			if !filepath.IsAbs(item.Tools[key]) {
				return nil, fmt.Errorf("%s: executable path for %q must be absolute: %q", plugin.Source, key, item.Tools[key])
			}
			fmt.Fprintf(&code, "[%s] = %s, ", luaQuote(key), luaQuote(item.Tools[key]))
		}
		code.WriteString("} },\n")
	}
	code.WriteString(`}
assert(#declarations == #installed, "Baxter declarations changed between sync and Rex load")
for index, item in ipairs(installed) do
  local declaration = declarations[index]
  assert(declaration.source == item.source, "Baxter declaration order changed for " .. item.source)
  if item.module ~= "" then
    local old_path = package.path
    package.path = item.imports .. old_path
    local ok, problem = pcall(function()
      local module = dofile(item.module)
      if declaration.setup then
        declaration.setup(module, { tools = item.tools })
      end
    end)
    package.path = old_path
    if not ok then
      error("Baxter " .. item.source .. " (" .. item.module .. "): " .. tostring(problem), 0)
    end
  end
end
`)
	// The main chunk above dofile is the actual Rex config, including when
	// the server was started with a different --config than Baxter's.
	fmt.Fprintf(&code, `local generation = %s
local config = debug.getinfo(3, "S").source
rex.action{
  name = %s, title = "Baxter: Loaded Generation", category = "Baxter",
  description = generation .. " via " .. config,
  run = function() return { generation = generation, config = config } end,
}
`, luaQuote(filepath.Dir(snapshot)), luaQuote(GenerationAction))
	return []byte(code.String()), nil
}

// luaQuote uses decimal byte escapes understood by Lua 5.1, including NUL.
func luaQuote(value string) string {
	var literal strings.Builder
	literal.WriteByte('"')
	for i := 0; i < len(value); i++ {
		b := value[i]
		switch {
		case b == '"' || b == '\\':
			literal.WriteByte('\\')
			literal.WriteByte(b)
		case b < 32 || b == 127:
			fmt.Fprintf(&literal, "\\%03d", b)
		default:
			literal.WriteByte(b)
		}
	}
	literal.WriteByte('"')
	return literal.String()
}
