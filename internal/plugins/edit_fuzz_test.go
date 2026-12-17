package plugins

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Arbitrary bytes reach the text editor, never the Lua interpreter.
func FuzzLocate(f *testing.F) {
	f.Add(tabbed, 2)
	f.Add(`return {{source="demo/repo",branch="main",module="init.lua"}}`, 1)
	f.Add("return {}", 0)
	f.Add("return { --[[", 0)
	f.Add("return { 'a\\", 1)
	f.Add("return { [=[}]=] }", 1)
	f.Fuzz(func(t *testing.T, src string, count int) {
		if len(src) > 8192 {
			return
		}
		list, err := locate(src, count)
		if err != nil {
			if !errors.Is(err, ErrNotEditable) {
				t.Fatal(err)
			}
			return
		}
		if len(list.entries) != count {
			t.Fatalf("located %d entries, expected %d", len(list.entries), count)
		}
		for _, entry := range list.entries {
			if entry.first <= list.open || entry.last < entry.first || entry.last >= list.close {
				t.Fatalf("invalid entry bounds %+v", entry)
			}
		}
		if !list.tokens[list.open].is("{") || !list.tokens[list.close].is("}") || list.open >= list.close {
			t.Fatal("invalid table bounds")
		}
		end := 0
		for _, tok := range list.tokens {
			if tok.start < end || tok.end <= tok.start || tok.end > len(src) {
				t.Fatalf("invalid token range %+v", tok)
			}
			end = tok.end
		}
	})
}

func FuzzDeclarationEdits(f *testing.F) {
	f.Add(uint8(0), uint16(1), "return { --")
	f.Add(uint8(7), uint16(33), "} 'tag' --[[")
	f.Add(uint8(12), uint16(0), "setup = function() end")
	f.Fuzz(func(t *testing.T, style uint8, patch uint16, comment string) {
		if len(comment) > 512 {
			return
		}
		// Keep generated Lua bounded and vary only data and literal syntax.
		comment = strings.Map(func(r rune) rune {
			if r < 32 || r > 126 {
				return ' '
			}
			return r
		}, comment)
		quote := []string{"'", "\""}[style&1]
		indent := []string{"", " ", "  ", "\t"}[(style>>1)&3]
		prefix := "-- fixture " + comment + "\n"
		other := indent + `{source="other/repo",branch="main",module="init.lua"},`
		body := func(version string) string {
			return "{\n" + indent + `{source="demo/repo",tag=` + quote + "v" + version + quote + `,module="init.lua",
   tools={demo="github:demo/repo@` + version + `",other="github:other/repo@1.0.0"},
   setup=function(p) p.setup({tag="v1.0.0",note="}"}) end},
` + other + "\n}"
		}
		src := prefix + "return " + body("1.0.0")
		plugin := Plugin{Source: "demo/new", Kind: "branch", Ref: "main", Module: "init.lua"}
		version := fmt.Sprintf("2.0.%d", patch)
		if style&8 != 0 {
			computed := []byte(prefix + "local items = " + body("1.0.0") + "\nreturn items")
			if _, _, err := Retag(t.Context(), computed, "demo/repo", "v"+version); !errors.Is(err, ErrNotEditable) {
				t.Fatalf("computed list: %v", err)
			}
			return
		}
		original, err := Parse(t.Context(), []byte(src))
		if err != nil {
			t.Fatal(err)
		}
		added, _, err := Add(t.Context(), []byte(src), plugin)
		if err != nil {
			t.Fatal(err)
		}
		removed, got, err := Remove(t.Context(), added, plugin.Source)
		if err != nil || !reflect.DeepEqual(got, original) || !strings.HasPrefix(string(removed), prefix) || !strings.Contains(string(removed), other) {
			t.Fatalf("round trip: %v\n%s", err, removed)
		}
		edited, _, err := Retag(t.Context(), []byte(src), "demo/repo", "v"+version)
		if err != nil || string(edited) != prefix+"return "+body(version) {
			t.Fatalf("retag: %v\n%s", err, edited)
		}
	})
}
