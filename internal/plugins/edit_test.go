package plugins

import (
	"errors"
	"strings"
	"testing"
)

const tabbed = `-- My plugins.
local version = "0.21.0"

return {
	{
		source = "DeepanshuMishraa/leaf",
		tag = "v0.21.0",
		module = "lua/leaf/init.lua",
		tools = { leaf = "github:DeepanshuMishraa/leaf@0.21.0" },
		setup = function(plugin, ctx)
			-- A comma, a brace } and a return inside a callback.
			local a, b = 1, "}"
			if a then return plugin.setup({ bin = { ctx.tools.leaf } }) end
		end,
	}, -- Leaf
	{ source = "owner/scripts", branch = "main", scripts = { echo = "echo.lua" } },
}
`

func TestAdd(t *testing.T) {
	sesh := Plugin{
		Source: "fullerzz/rex-plugin-sesh", Kind: "tag", Ref: "v0.2.0", Module: "lua/rex-sesh/init.lua",
		Tools:   map[string]string{"rex-sesh": "github:fullerzz/rex-plugin-sesh@0.2.0"},
		Signers: map[string]string{"rex-sesh": "fullerzz/rex-plugin-sesh/.github/workflows/release.yml"},
	}
	seshEntry := func(indent, unit string) string {
		return strings.NewReplacer("I", indent, "U", unit).Replace(`I{
IUsource = "fullerzz/rex-plugin-sesh",
IUtag = "v0.2.0",
IUmodule = "lua/rex-sesh/init.lua",
IUtools = { ["rex-sesh"] = "github:fullerzz/rex-plugin-sesh@0.2.0" },
IUsigners = { ["rex-sesh"] = "fullerzz/rex-plugin-sesh/.github/workflows/release.yml" },
I},
`)
	}
	script := Plugin{Source: "a/b", Kind: "branch", Ref: "main", Scripts: map[string]string{"end": "x.lua", "go": "y.lua"}}
	for _, test := range []struct {
		name, src string
		plugin    Plugin
		want      string
	}{
		{"tabs", tabbed, sesh, strings.TrimSuffix(tabbed, "}\n") + seshEntry("\t", "\t") + "}\n"},
		{"empty", "return {}\n", sesh, "return {\n" + seshEntry("\t", "\t") + "}\n"},
		{"empty lines", "return {\n}", sesh, "return {\n" + seshEntry("\t", "\t") + "}"},
		{
			"spaces without a trailing comma",
			"return {\n  { source = \"a/b\", tag = \"v1\", module = \"init.lua\" } -- first\n  -- more to come\n}\n",
			sesh,
			"return {\n  { source = \"a/b\", tag = \"v1\", module = \"init.lua\" }, -- first\n  -- more to come\n" + seshEntry("  ", "  ") + "}\n",
		},
		{
			"one line",
			`return { { source = "c/d", tag = "v1", module = "init.lua" } };`,
			script,
			"return { { source = \"c/d\", tag = \"v1\", module = \"init.lua\" },\n\t{\n\t\tsource = \"a/b\",\n\t\tbranch = \"main\",\n" +
				"\t\tscripts = { [\"end\"] = \"x.lua\", go = \"y.lua\" },\n\t},\n};",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, list, err := Add(t.Context(), []byte(test.src), test.plugin)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != test.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, test.want)
			}
			if last := list[len(list)-1]; last.Source != test.plugin.Source || last.Ref != test.plugin.Ref {
				t.Fatalf("parsed %+v", last)
			}
		})
	}
}

func TestAddRejectsInvalidEntries(t *testing.T) {
	for _, test := range []struct {
		name    string
		plugin  Plugin
		message string
	}{
		{"duplicate", Plugin{Source: "deepanshumishraa/LEAF", Kind: "tag", Ref: "v1", Module: "init.lua"}, "DeepanshuMishraa/leaf is already declared"},
		{"module", Plugin{Source: "a/b", Kind: "tag", Ref: "v1", Module: "../init.lua"}, "a/b: module"},
		{"nothing to load", Plugin{Source: "a/b", Kind: "tag", Ref: "v1"}, "declare a module or one or more scripts"},
		{"signer", Plugin{Source: "a/b", Kind: "tag", Ref: "v1", Module: "init.lua", Signers: map[string]string{"x": "a/b/.github/workflows/r.yml"}}, "names no declared tool"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, _, err := Add(t.Context(), []byte(tabbed), test.plugin)
			if err == nil || !strings.Contains(err.Error(), test.message) || strings.Contains(err.Error(), "entry 1") {
				t.Fatalf("Add = %v; want %q", err, test.message)
			}
		})
	}
}

func TestRemove(t *testing.T) {
	leafEnd := strings.Index(tabbed, "\t{ source = \"owner/scripts\"")
	leafStart := strings.Index(tabbed, "\t{\n")
	for _, test := range []struct{ name, src, source, want string }{
		{"multiple lines with a comment", tabbed, "deepanshumishraa/leaf", tabbed[:leafStart] + tabbed[leafEnd:]},
		{"last line", tabbed, "owner/scripts", tabbed[:leafEnd] + "}\n"},
		{
			"shared line",
			"return { { source = \"a/b\", tag = \"v1\", module = \"m.lua\" }, { source = \"c/d\", tag = \"v1\", module = \"m.lua\" } }\n",
			"a/b",
			"return { { source = \"c/d\", tag = \"v1\", module = \"m.lua\" } }\n",
		},
		{
			"only entry",
			"return {\n  { source = \"a/b\", tag = \"v1\", module = \"m.lua\" }\n}\n",
			"a/b",
			"return {\n}\n",
		},
		{
			"comment before the separator",
			"return {\n\t{ source = \"a/b\", tag = \"v1\", module = \"m.lua\" }\n\t-- c/d: pinned\n  , { source = \"c/d\", tag = \"v1\", module = \"m.lua\" } --[[ keep ]],\n}\n",
			"a/b",
			"return {\n\t-- c/d: pinned\n   { source = \"c/d\", tag = \"v1\", module = \"m.lua\" } --[[ keep ]],\n}\n",
		},
		{
			"long comment before the separator",
			"return {\n\t{ source = \"a/b\", tag = \"v1\", module = \"m.lua\" } --[[ keep ]],\n}\n",
			"a/b",
			"return {\n\t--[[ keep ]]\n}\n",
		},
		{
			"long comment after the entry",
			"return {\n\t{ source = \"a/b\", tag = \"v1\", module = \"m.lua\" }, --[[ kept\n]]\n}\n",
			"a/b",
			"return {\n\t--[[ kept\n]]\n}\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, list, err := Remove(t.Context(), []byte(test.src), test.source)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != test.want {
				t.Fatalf("got:\n%s\nwant:\n%s", got, test.want)
			}
			if indexOf(list, test.source) >= 0 {
				t.Fatalf("%s is still declared", test.source)
			}
		})
	}
	if _, _, err := Remove(t.Context(), []byte(tabbed), "owner/other"); err == nil || !strings.Contains(err.Error(), "absent from the list") {
		t.Fatalf("Remove of an undeclared source = %v", err)
	}
}

func TestRetag(t *testing.T) {
	got, list, err := Retag(t.Context(), []byte(tabbed), "deepanshumishraa/leaf", "v0.22.1")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer(`tag = "v0.21.0"`, `tag = "v0.22.1"`, `leaf@0.21.0"`, `leaf@0.22.1"`).Replace(tabbed)
	if string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if list[0].Ref != "v0.22.1" || list[0].Tools["leaf"] != "github:DeepanshuMishraa/leaf@0.22.1" {
		t.Fatalf("parsed %+v", list[0])
	}

	// A tool from another repository, or at another version, keeps its
	// version. So does a string outside the tools field.
	src := `return {{ source = 'a/b', tag = '1.0.0', module = "m.lua",
		tools = { b = 'github:A/B[exe=b]@v1.0.0', other = "github:c/d@1.0.0", old = "github:a/b@0.9.0" },
		setup = function(plugin) plugin.setup({ tools = { note = "github:a/b@1.0.0" }, tag = "1.0.0" }) end }}`
	got, _, err = Retag(t.Context(), []byte(src), "a/b", "1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	want = strings.NewReplacer(`'1.0.0'`, `'1.1.0'`, `@v1.0.0'`, `@v1.1.0'`).Replace(src)
	if string(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}

	if _, _, err := Retag(t.Context(), []byte(tabbed), "owner/scripts", "v2"); err == nil || !strings.Contains(err.Error(), "declares a branch") {
		t.Fatalf("Retag of a branch = %v", err)
	}
}

// Each list is valid for Rex, but its text does not show which entry to edit.
func TestEditsRefuseComputedLists(t *testing.T) {
	entry := `{ source = "a/b", tag = "v1.0.0", module = "m.lua" }`
	plugin := Plugin{Source: "c/d", Kind: "tag", Ref: "v1", Module: "m.lua"}
	for _, test := range []struct{ name, src string }{
		{"variable", "local list = { " + entry + " }\nreturn list"},
		{"call", "local function id(x) return x end\nreturn id({ " + entry + " })"},
		{"appended", "local list = {}\nlist[#list + 1] = " + entry + "\nreturn list"},
		{"loop", "local list = {}\nfor _, n in ipairs({ 'a/b' }) do list[#list + 1] = { source = n, tag = 'v1.0.0', module = 'm.lua' } end\nreturn list"},
		{"unpack", "local more = { " + entry + ", { source = 'e/f', branch = 'main', module = 'm.lua' } }\nreturn { unpack(more) }"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := Parse(t.Context(), []byte(test.src)); err != nil {
				t.Fatal(err)
			}
			if _, _, err := Add(t.Context(), []byte(test.src), plugin); !errors.Is(err, ErrNotEditable) {
				t.Errorf("Add = %v", err)
			}
			if _, _, err := Remove(t.Context(), []byte(test.src), "a/b"); !errors.Is(err, ErrNotEditable) {
				t.Errorf("Remove = %v", err)
			}
			if _, _, err := Retag(t.Context(), []byte(test.src), "a/b", "v1.1.0"); !errors.Is(err, ErrNotEditable) {
				t.Errorf("Retag = %v", err)
			}
		})
	}
	for _, test := range []struct{ name, src string }{
		{"concatenated tag", `local v = "1.0.0"` + "\n" + `return {{ source = "a/b", tag = "v" .. v, module = "m.lua" }}`},
		{"variable tag", `local v = "v1.0.0"` + "\n" + `return {{ source = "a/b", tag = v, module = "m.lua" }}`},
		{"computed tool", `local v = "1.0.0"` + "\n" + `return {{ source = "a/b", tag = "v1.0.0", module = "m.lua", tools = { b = "github:a/b@" .. v } }}`},
		{"keyed entries", `return { [2] = { source = "c/d", tag = "v1.0.0", module = "m.lua" }, [1] = { source = "a/b", tag = "v1.0.0", module = "m.lua" } }`},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, _, err := Retag(t.Context(), []byte(test.src), "a/b", "v1.1.0"); !errors.Is(err, ErrNotEditable) {
				t.Errorf("Retag = %v", err)
			}
		})
	}
}

func TestLexSkipsCommentsAndStrings(t *testing.T) {
	src := "--[==[ return { ]==]\nlocal s = [[\nreturn {]] .. 'it\\'s }' -- return {\nreturn { --[[ , ]] }\n"
	list, err := locate(src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := src[list.tokens[list.open].start:list.tokens[list.close].end]; got != "{ --[[ , ]] }" {
		t.Fatalf("located %q", got)
	}
	for _, unfinished := range []string{"return { 'a }", "return { [[a }", "return {} --[[ open"} {
		if _, err := locate(unfinished, 0); !errors.Is(err, ErrNotEditable) {
			t.Errorf("%q: %v", unfinished, err)
		}
	}
}
