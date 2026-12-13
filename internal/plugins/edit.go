package plugins

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// ErrNotEditable reports a plugin list that only its author can change. The
// list is Lua code, so Baxter edits the text of a literal `return { ... }`
// table and refuses anything it cannot map back to the parsed entries.
var ErrNotEditable = errors.New("the plugin list needs a manual edit")

// Add appends a declaration to the list in src. It returns the edited source
// and the plugins that source declares.
func Add(ctx context.Context, src []byte, plugin Plugin) ([]byte, []Plugin, error) {
	old, err := Parse(ctx, src)
	if err != nil {
		return nil, nil, err
	}
	if i := indexOf(old, plugin.Source); i >= 0 {
		return nil, nil, fmt.Errorf("%s is already declared", old[i].Source)
	}
	// Parsing the entry alone validates it and yields the same value that the
	// edited list must end with.
	alone, err := Parse(ctx, []byte("return {\n"+render(plugin, "", "\t")+"\n}\n"))
	if err != nil {
		var entry *EntryError
		if errors.As(err, &entry) {
			return nil, nil, entry.Err
		}
		return nil, nil, err
	}
	list, err := locate(string(src), len(old))
	if err != nil {
		return nil, nil, err
	}
	return verify(ctx, list.insert(alone[0]), append(old, alone[0]))
}

// Remove deletes the declaration of source from the list in src.
func Remove(ctx context.Context, src []byte, source string) ([]byte, []Plugin, error) {
	old, err := Parse(ctx, src)
	if err != nil {
		return nil, nil, err
	}
	index := indexOf(old, source)
	if index < 0 {
		return nil, nil, fmt.Errorf("plugin %q is absent from the list", source)
	}
	list, err := locate(string(src), len(old))
	if err != nil {
		return nil, nil, err
	}
	return verify(ctx, list.remove(index), slices.Delete(old, index, index+1))
}

// Retag points the tag declaration of source at another tag. A github: tool
// of the same repository at the old version moves with the tag, so the module
// and its executable stay on one release.
func Retag(ctx context.Context, src []byte, source, tag string) ([]byte, []Plugin, error) {
	old, err := Parse(ctx, src)
	if err != nil {
		return nil, nil, err
	}
	index := indexOf(old, source)
	if index < 0 {
		return nil, nil, fmt.Errorf("plugin %q is absent from the list", source)
	}
	current := old[index]
	if current.Kind != "tag" {
		return nil, nil, fmt.Errorf("%s declares a %s, not a tag", current.Source, current.Kind)
	}
	list, err := locate(string(src), len(old))
	if err != nil {
		return nil, nil, err
	}
	edited, err := list.retag(index, current, tag)
	if err != nil {
		return nil, nil, err
	}
	want := current
	want.Ref = tag
	want.Tools = maps.Clone(current.Tools)
	for name, spec := range want.Tools {
		if moved, ok := retagSpec(spec, current.Source, current.Ref, tag); ok {
			want.Tools[name] = moved
		}
	}
	old[index] = want
	return verify(ctx, edited, old)
}

func indexOf(list []Plugin, source string) int {
	return slices.IndexFunc(list, func(p Plugin) bool { return strings.EqualFold(p.Source, source) })
}

// verify accepts an edit only if the result declares exactly the plugins the
// edit intended. The text edit is a heuristic. This check is the guarantee.
func verify(ctx context.Context, edited string, want []Plugin) ([]byte, []Plugin, error) {
	got, err := Parse(ctx, []byte(edited))
	if err != nil {
		return nil, nil, fmt.Errorf("%w: the edit produced an invalid list: %w", ErrNotEditable, err)
	}
	same := func(a, b Plugin) bool {
		return a.Source == b.Source && a.Kind == b.Kind && a.Ref == b.Ref && a.Module == b.Module &&
			maps.Equal(a.Tools, b.Tools) && maps.Equal(a.Scripts, b.Scripts) && maps.Equal(a.Signers, b.Signers)
	}
	if !slices.EqualFunc(got, want, same) {
		return nil, nil, fmt.Errorf("%w: the edit would change other declarations", ErrNotEditable)
	}
	return []byte(edited), got, nil
}

// token is a Lua lexeme with its byte range in the source. Comments and
// whitespace produce no tokens.
type token struct {
	text       string
	start, end int
	str        bool
}

func (t token) is(text string) bool { return !t.str && t.text == text }

func lex(src string) ([]token, error) {
	var tokens []token
	i := 0
	for i < len(src) {
		c := src[i]
		end := i + 1
		str := false
		switch {
		case strings.ContainsRune(" \t\r\n\f\v", rune(c)):
			i++
			continue
		case strings.HasPrefix(src[i:], "--"):
			end, long := longBracket(src, i+2)
			switch {
			case !long:
				i = lineEnd(src, i)
			case end < 0:
				return nil, errors.New("unfinished long comment")
			default:
				i = end
			}
			continue
		case c == '[':
			if closing, long := longBracket(src, i); long {
				if closing < 0 {
					return nil, errors.New("unfinished long string")
				}
				end, str = closing, true
			}
		case c == '"' || c == '\'':
			for end < len(src) && src[end] != c {
				if src[end] == '\n' {
					return nil, errors.New("unfinished string")
				}
				if src[end] == '\\' {
					end++
				}
				end++
			}
			if end >= len(src) {
				return nil, errors.New("unfinished string")
			}
			end, str = end+1, true
		case isWord(c):
			for end < len(src) && isWord(src[end]) {
				end++
			}
		}
		tokens = append(tokens, token{text: src[i:end], start: i, end: end, str: str})
		i = end
	}
	return tokens, nil
}

func isWord(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// longBracket reports whether a long bracket such as [[ or [==[ opens at i,
// and the offset after its closing bracket, or -1 if it never closes.
func longBracket(src string, i int) (end int, ok bool) {
	if i >= len(src) || src[i] != '[' {
		return 0, false
	}
	level := 0
	for i+1+level < len(src) && src[i+1+level] == '=' {
		level++
	}
	body := i + 1 + level
	if body >= len(src) || src[body] != '[' {
		return 0, false
	}
	closing := "]" + strings.Repeat("=", level) + "]"
	found := strings.Index(src[body+1:], closing)
	if found < 0 {
		return -1, true
	}
	return body + 1 + found + len(closing), true
}

func lineStart(src string, i int) int { return strings.LastIndexByte(src[:i], '\n') + 1 }

// lineEnd returns the offset of the newline that ends the line at i, or the
// length of src on its last line.
func lineEnd(src string, i int) int {
	if n := strings.IndexByte(src[i:], '\n'); n >= 0 {
		return i + n
	}
	return len(src)
}

func blank(s string) bool { return strings.Trim(s, " \t\r") == "" }

// nesting reports how a token changes the depth of brackets and blocks. Both
// kinds hide commas and return statements that belong to an inner construct.
func nesting(t token) int {
	if t.str {
		return 0
	}
	switch t.text {
	case "{", "(", "[", "function", "do", "if", "repeat":
		return 1
	case "}", ")", "]", "end", "until":
		return -1
	}
	return 0
}

// span is one list entry: the token range of its expression and the
// separator that follows it, or -1.
type span struct{ first, last, sep int }

// list is the table that the chunk returns, located in its source text.
type list struct {
	src         string
	tokens      []token
	open, close int
	entries     []span
	// indent is the indentation of the line that holds the return keyword.
	indent string
}

// locate finds the returned table and its entries. It refuses a list whose
// entries it cannot match one to one with the count parsed declarations.
func locate(src string, count int) (list, error) {
	tokens, err := lex(src)
	if err != nil {
		return list{}, fmt.Errorf("%w: %w", ErrNotEditable, err)
	}
	found := list{src: src, tokens: tokens, open: -1, close: -1}
	depth := 0
	for i, t := range tokens {
		if depth == 0 && t.is("return") {
			found.open = i + 1
			prefix := src[lineStart(src, t.start):t.start]
			found.indent = prefix[:len(prefix)-len(strings.TrimLeft(prefix, " \t"))]
			break
		}
		depth += nesting(t)
	}
	if found.open < 0 || found.open >= len(tokens) || !tokens[found.open].is("{") {
		return list{}, fmt.Errorf("%w: it must end with a literal `return { ... }` table", ErrNotEditable)
	}
	entry := span{first: -1, sep: -1}
	depth = 0
	for i := found.open + 1; i < len(tokens) && found.close < 0; i++ {
		t := tokens[i]
		switch {
		case depth == 0 && t.is("}"):
			found.close = i
		case depth == 0 && (t.is(",") || t.is(";")):
			if entry.first < 0 {
				return list{}, fmt.Errorf("%w: unexpected %q in the returned table", ErrNotEditable, t.text)
			}
			entry.sep = i
			found.entries = append(found.entries, entry)
			entry = span{first: -1, sep: -1}
		default:
			if entry.first < 0 {
				entry.first = i
			}
			entry.last = i
			depth += nesting(t)
		}
	}
	if entry.first >= 0 {
		found.entries = append(found.entries, entry)
	}
	rest := tokens[min(found.close+1, len(tokens)):]
	if found.close < 0 || len(rest) > 1 || (len(rest) == 1 && !rest[0].is(";")) {
		return list{}, fmt.Errorf("%w: it must end with a literal `return { ... }` table", ErrNotEditable)
	}
	if len(found.entries) != count {
		return list{}, fmt.Errorf("%w: the returned table has %d entries for %d declarations", ErrNotEditable, len(found.entries), count)
	}
	return found, nil
}

// insert writes a declaration after the last entry, in the indentation of the
// entries already present.
func (l list) insert(plugin Plugin) string {
	src := l.src
	closing := l.tokens[l.close].start
	indent, unit := l.indent+"\t", "\t"
	tail := l.tokens[l.open].end
	comma := ""
	if n := len(l.entries); n > 0 {
		last := l.entries[n-1]
		start := l.tokens[last.first].start
		if line := lineStart(src, start); blank(src[line:start]) {
			indent = src[line:start]
			if extra := strings.TrimPrefix(indent, l.indent); extra != "" && !strings.Contains(extra, "\t") {
				unit = extra
			}
		}
		tail = l.tokens[last.last].end
		if last.sep < 0 {
			comma = ","
		} else {
			tail = l.tokens[last.sep].end
		}
	}
	entry := render(plugin, indent, unit)
	if line := lineStart(src, closing); line >= tail && blank(src[line:closing]) {
		// The closing brace has its own line. Comments above it stay in place.
		return src[:tail] + comma + src[tail:line] + entry + "\n" + src[line:]
	}
	between := src[tail:closing]
	if blank(between) {
		between = ""
	}
	return src[:tail] + comma + between + "\n" + entry + "\n" + l.indent + src[closing:]
}

// remove deletes an entry with its separator. An entry that starts its line
// takes the rest of its last line with it, including a trailing comment. A
// comment between the entry and its separator belongs to what follows and stays.
func (l list) remove(index int) string {
	src := l.src
	entry := l.entries[index]
	start, end := l.tokens[entry.first].start, l.tokens[entry.last].end
	tail := src[end:]
	if entry.sep >= 0 {
		sep := l.tokens[entry.sep]
		tail = src[sep.end:]
		if between := src[end:sep.start]; strings.TrimSpace(between) != "" {
			tail = between + tail
		}
	}
	rest := tail[:lineEnd(tail, 0)]
	comment := strings.TrimLeft(rest, " \t")
	if _, long := longBracket(comment, 2); strings.HasPrefix(comment, "--") && !long {
		comment = ""
	}
	if line := lineStart(src, start); blank(src[line:start]) && blank(comment) {
		return src[:line] + tail[min(len(rest)+1, len(tail)):]
	}
	return src[:start] + tail[len(rest)-len(strings.TrimLeft(rest, " \t")):]
}

var plainTag = regexp.MustCompile(`^[A-Za-z0-9._/+-]+$`)

// retag rewrites the `tag = "..."` field of a literal entry and the tool
// specifications that follow the tag.
func (l list) retag(index int, plugin Plugin, tag string) (string, error) {
	entry := l.entries[index]
	tokens := l.tokens[entry.first : entry.last+1]
	if len(tokens) < 2 || !tokens[0].is("{") || !tokens[len(tokens)-1].is("}") {
		return "", fmt.Errorf("%w: the %s entry is not a literal table", ErrNotEditable, plugin.Source)
	}
	type change struct {
		at   token
		text string
	}
	var changes []change
	fields := 0
	depth := 0
	// tools is set inside the value of the tools field, where each string is
	// a specification. Strings elsewhere, such as in setup, stay as written.
	tools := false
	for i := 1; i < len(tokens)-1; i++ {
		t := tokens[i]
		switch {
		case depth == 0 && t.is("tag") && tokens[i+1].is("="):
			// The value must be the whole field: one quoted string.
			value := tokens[min(i+2, len(tokens)-1)]
			after := tokens[min(i+3, len(tokens)-1)]
			quoted := value.str && strings.ContainsRune(`"'`, rune(value.text[0]))
			ends := after.is(",") || after.is(";") || after.is("}")
			if !quoted || !ends || !plainTag.MatchString(tag) {
				return "", fmt.Errorf("%w: the tag of %s is not a plain string", ErrNotEditable, plugin.Source)
			}
			fields++
			changes = append(changes, change{value, value.text[:1] + tag + value.text[:1]})
			i += 2
		case depth == 0 && t.is("tools") && tokens[i+1].is("="):
			tools = true
		case t.str:
			if !tools || depth != 1 || !strings.ContainsRune(`"'`, rune(t.text[0])) || strings.Contains(t.text, `\`) {
				continue
			}
			if moved, ok := retagSpec(t.text[1:len(t.text)-1], plugin.Source, plugin.Ref, tag); ok {
				changes = append(changes, change{t, t.text[:1] + moved + t.text[:1]})
			}
		default:
			depth += nesting(t)
			if depth == 0 && (t.is(",") || t.is(";")) {
				tools = false
			}
		}
	}
	if fields != 1 {
		return "", fmt.Errorf("%w: found no single tag field in the %s entry", ErrNotEditable, plugin.Source)
	}
	src := l.src
	for _, c := range slices.Backward(changes) {
		src = src[:c.at.start] + c.text + src[c.at.end:]
	}
	return src, nil
}

var githubSpec = regexp.MustCompile(`^(github:([^@\[\s]+)(?:\[[^\]]*\])?@v?)(.+)$`)

// retagSpec moves a github: tool specification of the plugin's own repository
// from the release of one tag to the release of another.
func retagSpec(spec, source, from, to string) (string, bool) {
	match := githubSpec.FindStringSubmatch(spec)
	if match == nil || !strings.EqualFold(match[2], source) || match[3] != strings.TrimPrefix(from, "v") {
		return "", false
	}
	return match[1] + strings.TrimPrefix(to, "v"), true
}

var (
	identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	keywords   = strings.Fields("and break do else elseif end false for function goto if in local nil not or repeat return then true until while")
)

// render formats a declaration as a table constructor with a trailing comma.
func render(plugin Plugin, indent, unit string) string {
	var b strings.Builder
	field := func(name, value string) { b.WriteString(indent + unit + name + " = " + value + ",\n") }
	b.WriteString(indent + "{\n")
	field("source", luaQuote(plugin.Source))
	field(plugin.Kind, luaQuote(plugin.Ref))
	if plugin.Module != "" {
		field("module", luaQuote(plugin.Module))
	}
	for _, table := range []struct {
		name   string
		values map[string]string
	}{{"scripts", plugin.Scripts}, {"tools", plugin.Tools}, {"signers", plugin.Signers}} {
		if len(table.values) == 0 {
			continue
		}
		pairs := make([]string, 0, len(table.values))
		for _, key := range slices.Sorted(maps.Keys(table.values)) {
			name := key
			if !identifier.MatchString(key) || slices.Contains(keywords, key) {
				name = "[" + luaQuote(key) + "]"
			}
			pairs = append(pairs, name+" = "+luaQuote(table.values[key]))
		}
		field(table.name, "{ "+strings.Join(pairs, ", ")+" }")
	}
	b.WriteString(indent + "},")
	return b.String()
}
