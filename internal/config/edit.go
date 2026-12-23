package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// tableHeader matches a TOML table or array-of-tables header line.
var tableHeader = regexp.MustCompile(`^\s*\[\[?\s*([A-Za-z0-9_."-]+)\s*\]\]?\s*(#.*)?$`)

// SetControl returns raw (config.toml's contents) with its [control] table
// replaced by m, keeping every other line — comments included — as written.
// A file without [control] gains one at the end. The result is parsed and
// validated before it is returned, so a caller never writes a file nodwyn
// would refuse to load. A model that names a server is written with the
// server's name, not the provider, dialect, URL and credential Parse copied from it.
func SetControl(raw []byte, m Model) ([]byte, Config, error) {
	return setTable(raw, "control", tableBlock("control", m))
}

// SetModel returns raw with its [models.NAME] table replaced by m, as
// SetControl does for [control]: the models a person can choose between are
// these tables (ADR 41). The name is what (model-turn "NAME") asks.
func SetModel(raw []byte, name string, m Model) ([]byte, Config, error) {
	if !keyName.MatchString(name) {
		return nil, Config{}, fmt.Errorf("config: %q is not a model name: use letters, digits, - and _", name)
	}
	return setTable(raw, "models."+name, tableBlock("models."+name, m))
}

// RemoveModel returns raw without its [models.NAME] table, and every other
// line as it was. A name config.toml does not have changes nothing.
func RemoveModel(raw []byte, name string) ([]byte, Config, error) {
	if !keyName.MatchString(name) {
		return nil, Config{}, fmt.Errorf("config: %q is not a model name", name)
	}
	return setTable(raw, "models."+name, "")
}

// RemoveServer returns raw without its [servers.NAME] table. The result is
// parsed as every edit's is, so a server a model still names is refused by
// the loader's own words.
func RemoveServer(raw []byte, name string) ([]byte, Config, error) {
	if !keyName.MatchString(name) {
		return nil, Config{}, fmt.Errorf("config: %q is not a server name", name)
	}
	return setTable(raw, "servers."+name, "")
}

// SetServer returns raw with its [servers.NAME] table replaced by s, as
// SetControl does for [control]. The models that name the server reach it
// at its new address and with its new key.
func SetServer(raw []byte, name string, s Server) ([]byte, Config, error) {
	if !keyName.MatchString(name) {
		return nil, Config{}, fmt.Errorf("config: %q is not a server name: use letters, digits, - and _", name)
	}
	return setTable(raw, "servers."+name, tableBlock("servers."+name, s))
}

// setTable replaces table, and any table under it, with block; an empty
// block removes it. The comments and blank lines after the table's last
// setting belong to the table that follows, as Edit reads them, and stay.
func setTable(raw []byte, table, block string) ([]byte, Config, error) {
	lines := strings.SplitAfter(string(raw), "\n")
	var out strings.Builder
	replaced, skipping := false, false
	var held []string // comments and blank lines met while skipping
	for _, line := range lines {
		if match := tableHeader.FindStringSubmatch(strings.TrimRight(line, "\r\n")); match != nil {
			name := strings.Trim(match[1], `"`)
			if name == table || strings.HasPrefix(name, table+".") {
				if !replaced {
					out.WriteString(block)
					replaced = true
				}
				skipping, held = true, nil
				continue
			}
			if skipping {
				// The next table's own lines: what came before its header
				// after the last setting, its leading blank lines dropped,
				// since the block ends with one.
				for len(held) > 0 && strings.TrimSpace(held[0]) == "" {
					held = held[1:]
				}
				for _, h := range held {
					out.WriteString(h)
				}
				skipping, held = false, nil
			}
		}
		if skipping {
			if t := strings.TrimSpace(line); t == "" || strings.HasPrefix(t, "#") {
				held = append(held, line)
			} else {
				held = nil // a setting: what was held was the table's own
			}
			continue
		}
		out.WriteString(line)
	}
	text := out.String()
	if !replaced && block != "" {
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		if text != "" {
			text += "\n"
		}
		text += block
	}
	cfg, err := Parse([]byte(text))
	if err != nil {
		return nil, Config{}, err
	}
	return []byte(text), cfg, nil
}

// SetKey returns raw (config.toml's contents) with key in table set to the
// string value, as Edit does.
func SetKey(raw []byte, table, key, value string) ([]byte, Config, error) {
	return Edit(raw, Change{Table: table, Key: key, Value: value})
}

// A Change sets Key in Table to Value: a string, bool, int64, float64 or a
// list of strings. A nil Value removes the key, so its default applies.
type Change struct {
	Table, Key string
	Value      any
}

var (
	tableName = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`)
	keyName   = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

// Edit returns raw (config.toml's contents) with changes made in order,
// keeping every other line, comments included, as written: an existing
// assignment is replaced or removed in place, a missing one is added at the
// end of its table, and a missing table at the end of the file. Only the
// result is parsed and validated, so changes that are valid only together
// may be made at once; a caller never writes a file nodwyn would refuse to load.
func Edit(raw []byte, changes ...Change) ([]byte, Config, error) {
	text := string(raw)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	lines := strings.SplitAfter(text, "\n")
	lines = lines[:len(lines)-1] // the empty string after the final newline
	for _, c := range changes {
		var err error
		if lines, err = edit(lines, c); err != nil {
			return nil, Config{}, err
		}
	}
	text = strings.Join(lines, "")
	cfg, err := Parse([]byte(text))
	if err != nil {
		return nil, Config{}, err
	}
	return []byte(text), cfg, nil
}

func edit(lines []string, c Change) ([]string, error) {
	if !tableName.MatchString(c.Table) || !keyName.MatchString(c.Key) {
		return nil, fmt.Errorf("config: no setting %s.%s", c.Table, c.Key)
	}
	// A retired limit loads, so a file that has one still works, but
	// nothing reads it: writing one would be a setting that does nothing.
	// Removing one tidies the file.
	if c.Value != nil && retiredLimits[c.Table+"."+c.Key] {
		return nil, fmt.Errorf("config: no setting %s.%s: a task's limits are its own, set on the task (ADR 49, amended 2026-10-27)", c.Table, c.Key)
	}
	var line string
	if c.Value != nil {
		value, err := literal(c.Value)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", c.Table, c.Key, err)
		}
		line = fmt.Sprintf("%s = %s\n", c.Key, value)
	}
	assign := regexp.MustCompile(`^\s*` + regexp.QuoteMeta(c.Key) + `\s*=`)
	in, found, at := false, false, -1
	for i, l := range lines {
		if match := tableHeader.FindStringSubmatch(strings.TrimRight(l, "\r\n")); match != nil {
			in = strings.Trim(match[1], `"`) == c.Table
			if in {
				found, at = true, i+1
			}
			continue
		}
		if !in {
			continue
		}
		if assign.MatchString(l) {
			// A list written by hand over several lines is replaced or
			// removed whole: replacing its first line alone would leave the
			// rest to make the file one nodwyn refuses.
			end := valueEnd(lines, i)
			if line == "" {
				return append(lines[:i:i], lines[end+1:]...), nil
			}
			return append(lines[:i:i], append([]string{line}, lines[end+1:]...)...), nil
		}
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") {
			at = i + 1 // after the table's last setting
		}
	}
	switch {
	case line == "": // nothing to remove
	case found:
		lines = append(lines[:at:at], append([]string{line}, lines[at:]...)...)
	default:
		if len(lines) > 0 {
			lines = append(lines, "\n")
		}
		lines = append(lines, "["+c.Table+"]\n", line)
	}
	return lines, nil
}

// valueEnd is the line an assignment starting on line i ends on: i itself,
// unless its value is an array whose closing bracket is on a later line.
// Brackets inside strings and comments do not count; an array that never
// closes ends on i, and the parse of the result refuses it.
func valueEnd(lines []string, i int) int {
	_, value, _ := strings.Cut(lines[i], "=")
	if !strings.HasPrefix(strings.TrimSpace(value), "[") {
		return i
	}
	depth := 0
	for j := i; j < len(lines); j++ {
		text := lines[j]
		if j == i {
			text = value
		}
		var in rune
		for k := 0; k < len(text); k++ {
			c := rune(text[k])
			switch {
			case in != 0:
				if c == '\\' && in == '"' {
					k++
				} else if c == in {
					in = 0
				}
			case c == '"' || c == '\'':
				in = c
			case c == '#':
				k = len(text)
			case c == '[':
				depth++
			case c == ']':
				if depth--; depth == 0 {
					return j
				}
			}
		}
	}
	return i
}

// literal writes a TOML value. A float always has a decimal point, so it
// reads back as a float.
func literal(v any) (string, error) {
	switch v := v.(type) {
	case []string:
		quoted := make([]string, len(v))
		for i, item := range v {
			quoted[i] = quote(item)
		}
		return "[" + strings.Join(quoted, ", ") + "]", nil
	case string:
		return quote(v), nil
	case bool:
		return strconv.FormatBool(v), nil
	case int:
		return strconv.Itoa(v), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return "", fmt.Errorf("%v is not a number TOML can hold", v)
		}
		s := strconv.FormatFloat(v, 'f', -1, 64)
		if !strings.Contains(s, ".") {
			s += ".0"
		}
		return s, nil
	}
	return "", fmt.Errorf("a %T is not a setting's value", v)
}

// Keys reports which settings config.toml's contents set, by dotted name
// such as "loop.shell_timeout".
func Keys(raw []byte) (map[string]bool, error) {
	var c Config
	md, err := toml.Decode(string(raw), &c)
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, k := range md.Keys() {
		set[k.String()] = true
	}
	return set, nil
}

// Value is setting key of table in c, as config.toml spells it: a string,
// bool, int64, float64 or list of strings, or nil for an optional setting
// left unset (such as control.temperature). ok is false when c has no such setting.
func (c Config) Value(table, key string) (value any, ok bool) {
	v := reflect.ValueOf(c)
	for _, name := range append(strings.Split(table, "."), key) {
		if v.Kind() != reflect.Struct {
			return nil, false
		}
		field, found := tomlField(v, name)
		if !found {
			return nil, false
		}
		v = field
	}
	return plain(v)
}

// plain is the value of a setting's field, as literal writes it; nil for an
// optional one left unset, and not ok for a table.
func plain(v reflect.Value) (value any, ok bool) {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil, true
		}
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.String:
		return v.String(), true
	case reflect.Bool:
		return v.Bool(), true
	case reflect.Int, reflect.Int64:
		return v.Int(), true
	case reflect.Float64:
		return v.Float(), true
	case reflect.Slice:
		if list, ok := v.Interface().([]string); ok {
			return list, true
		}
	}
	return nil, false
}

func tomlField(v reflect.Value, name string) (reflect.Value, bool) {
	for i := range v.NumField() {
		if tag, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("toml"), ","); tag == name {
			return v.Field(i), true
		}
	}
	return reflect.Value{}, false
}

// tableBlock is the table named table holding v, a Model or a Server: each
// field that is set, by its toml name, in the order the type lists them. A
// model that names a server has nothing written of what Parse copied from it.
func tableBlock(table string, v any) string {
	if m, ok := v.(Model); ok && m.Server != "" {
		m.Provider, m.Dialect, m.URL, m.Credential = "", "", "", ""
		v = m
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[%s]\n", table)
	fields := reflect.ValueOf(v)
	for i := range fields.NumField() {
		field := fields.Field(i)
		if field.IsZero() || field.Kind() == reflect.Slice && field.Len() == 0 {
			continue
		}
		name, _, _ := strings.Cut(fields.Type().Field(i).Tag.Get("toml"), ",")
		value, _ := plain(field)
		// A number TOML cannot hold is written as nothing, which the parse of
		// the result refuses.
		text, _ := literal(value)
		fmt.Fprintf(&b, "%s = %s\n", name, text)
	}
	b.WriteString("\n")
	return b.String()
}

// quote writes a TOML basic string. JSON's escapes are a subset of TOML's.
func quote(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

// WriteFile replaces path with raw atomically, mode 0600, creating its
// directory privately. The configuration holds no secret, but it names
// where content goes, so it is the user's alone.
func WriteFile(path string, raw []byte) error {
	if !filepath.IsAbs(path) {
		return errors.New("config: path must be absolute")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("config: %s is not a regular file", path)
	}
	tmp, err := os.CreateTemp(dir, ".config-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(raw)
	serr := tmp.Sync()
	cerr := tmp.Close()
	if err := errors.Join(werr, serr, cerr, os.Chmod(tmp.Name(), 0o600)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}
