package guard

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/fclaude/nodwyn/test/fakes/must"
)

// FileSecrets finds the values a command could print from the workspace's
// denylisted files: a .env's values under secret names and its long values,
// a key file's long lines, a .netrc's password; not a .env's ordinary
// settings, not a file the denylist does not name, not a vendored tree's.
func TestFileSecretsAreTheValuesOfDenylistedFiles(t *testing.T) {
	root := t.TempDir()
	must.WriteFile(t, filepath.Join(root, ".env"), []byte("# local\nNODE_ENV=development\nPORT=3000\nDB_PASSWORD=\"correct horse\"\nexport STRIPE=abcdefghijklmnopqrstu\nAPI_KEY=short1 # a comment\n"), 0o600)
	must.MkdirAll(t, filepath.Join(root, "deploy"), 0o755)
	must.WriteFile(t, filepath.Join(root, "deploy", "server.key"), []byte("-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASC\n-----END PRIVATE KEY-----\n"), 0o600)
	must.WriteFile(t, filepath.Join(root, ".netrc"), []byte("machine example.com login me password hunter22\n"), 0o600)
	must.WriteFile(t, filepath.Join(root, "notes.txt"), []byte("PASSWORD=not-a-denylisted-file\n"), 0o644)
	must.MkdirAll(t, filepath.Join(root, "node_modules", "pkg"), 0o755)
	must.WriteFile(t, filepath.Join(root, "node_modules", "pkg", ".env"), []byte("TOKEN=vendored-token-value\n"), 0o644)

	got := DefaultDenylist().FileSecrets(root)
	for _, want := range []string{"correct horse", "abcdefghijklmnopqrstu", "short1", "MIIEvQIBADANBgkqhkiG9w0BAQEFAASC", "hunter22"} {
		if !slices.Contains(got, want) {
			t.Errorf("FileSecrets has not %q: %q", want, got)
		}
	}
	for _, not := range []string{"development", "3000", "not-a-denylisted-file", "vendored-token-value", "example.com"} {
		if slices.Contains(got, not) {
			t.Errorf("FileSecrets has %q: %q", not, got)
		}
	}
	for i := 1; i < len(got); i++ {
		if len(got[i]) > len(got[i-1]) {
			t.Fatalf("not longest first: %q", got)
		}
	}
}
