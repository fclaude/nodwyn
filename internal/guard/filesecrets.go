package guard

import (
	"bufio"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// The file tools refuse a file the denylist names, but a command in the work
// box reads the workspace freely (ADR 65), and the box is not narrowed for it:
// programs a task runs load their .env as they would anywhere. What the model
// must not see is the file's secrets, so the session redacts them from
// everything it records, wherever they turn up (ADR 65, amended 2026-12-19).
// FileSecrets finds them.

const (
	// fileSecretsDepth is how many folders below a root are looked in, and
	// fileSecretsEntries how many entries are looked at in all, so that a
	// large tree costs a bounded walk at each turn.
	fileSecretsDepth   = 6
	fileSecretsEntries = 50000
	// fileSecretsMax is the most of one file that is read.
	fileSecretsMax = 256 << 10
	// A value shorter than minSecret is not redacted: "true", a port, a
	// short word would be cut from every output that holds it.
	minSecret = 6
	// A token of longTokenLen or more with no space is taken as a secret
	// whatever its name: an API key under a name that does not say so.
	longTokenLen = 16
)

// fileSecretsSkip are folders no workspace keeps its own credentials in:
// vendored and built trees, and git's.
var fileSecretsSkip = map[string]bool{".git": true, "node_modules": true, "vendor": true, "third_party": true, "dist": true, "build": true, "target": true, ".venv": true, "venv": true, "__pycache__": true}

// secretNames are the words in a variable's name that say its value is a
// secret, upper case.
var secretNames = []string{"SECRET", "PASSWORD", "PASSWD", "PASS", "PWD", "TOKEN", "KEY", "AUTH", "CREDENTIAL", "PRIVATE", "DSN", "SALT", "COOKIE", "SESSION", "SIGNATURE", "CERT"}

// FileSecrets returns the secrets of the files under roots that the denylist
// names, each at most once, longest first. A .env-like file gives the value
// of each variable whose name says it is a secret, and every long value; any
// other text file gives its long tokens (a key file's lines, a .netrc's
// password). Binary files (a keystore) give nothing: a command that prints
// one prints no text the model could use.
func (d PathDenylist) FileSecrets(roots ...string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(v string) {
		if len(v) >= minSecret && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	entries := 0
	for _, root := range roots {
		if root == "" {
			continue
		}
		_ = filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
			entries++
			if err != nil || entries > fileSecretsEntries {
				if e != nil && e.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			if e.IsDir() {
				if rel != "." && (fileSecretsSkip[e.Name()] || strings.Count(rel, string(filepath.Separator)) >= fileSecretsDepth) {
					return filepath.SkipDir
				}
				return nil
			}
			if !e.Type().IsRegular() || d.credentialName(e.Name()) == "" {
				return nil
			}
			for _, v := range secretsOf(e.Name(), path) {
				add(v)
			}
			return nil
		})
	}
	// Longest first, so a value that holds a shorter one is found whole.
	slices.SortStableFunc(out, func(a, b string) int { return len(b) - len(a) })
	return out
}

// secretsOf reads one denylisted file and returns its secret values.
func secretsOf(name, path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	b := make([]byte, fileSecretsMax)
	n, _ := f.Read(b)
	b = b[:n]
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return nil
	}
	env := strings.HasPrefix(strings.ToLower(name), ".env")
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64<<10), fileSecretsMax)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-----") {
			continue
		}
		if key, value, ok := envAssignment(line); ok {
			if value != "" && (secretName(key) || len(value) >= longTokenLen && !strings.ContainsAny(value, " \t")) {
				out = append(out, value)
			}
			if env {
				continue
			}
		} else if env {
			continue
		}
		// Not an assignment, or not a .env: its long tokens.
		for _, tok := range strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == '\t' || r == '=' || r == ':' || r == '"' || r == '\'' }) {
			if len(tok) >= longTokenLen {
				out = append(out, tok)
			}
		}
		// A .netrc says "password VALUE": a short password is still one.
		fields := strings.Fields(line)
		for i := 0; i+1 < len(fields); i++ {
			if strings.EqualFold(fields[i], "password") {
				out = append(out, fields[i+1])
			}
		}
	}
	return out
}

// envAssignment splits NAME=VALUE (or NAME = VALUE, or NAME: VALUE, with an
// optional "export "), unquoting the value.
func envAssignment(line string) (key, value string, ok bool) {
	line = strings.TrimPrefix(line, "export ")
	i := strings.IndexAny(line, "=:")
	if i <= 0 {
		return "", "", false
	}
	key = strings.TrimSpace(line[:i])
	if key == "" || strings.ContainsAny(key, " \t\"'") {
		return "", "", false
	}
	value = strings.TrimSpace(line[i+1:])
	if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
		value = value[1 : len(value)-1]
	} else if j := strings.Index(value, " #"); j >= 0 {
		value = strings.TrimSpace(value[:j])
	}
	return key, value, true
}

// secretName says whether a variable's name says its value is a secret.
func secretName(key string) bool {
	key = strings.ToUpper(key)
	for _, w := range secretNames {
		if strings.Contains(key, w) {
			return true
		}
	}
	return false
}
