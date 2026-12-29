package keychain

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// A refreshed token set whose save failed stays in effect across the next
// reload: the provider already retired the refresh token the file holds, so
// reading the file back would burn the grant (P2-007).
func TestOAuth2UnsavedRefreshSurvivesTheNextReload(t *testing.T) {
	st, srv, c := oauthStore(t)
	srv.SetRotate(true)
	h, err := st.AddOAuth2(context.Background(), "docs", grant(srv), srv.Browser)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(st.path)
	c.Add(time.Hour - 30*time.Second)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	err = st.Refresh(context.Background(), h.ID, nil)
	if chmodErr := os.Chmod(dir, 0o700); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	if err == nil {
		t.Skip("the directory stayed writable (running as root?)")
	}
	c.Add(time.Hour)
	if err := st.Refresh(context.Background(), h.ID, nil); err != nil {
		t.Fatalf("second refresh after a failed save: %v", err)
	}
	if info, _ := st.Info(h.ID); info.NeedsReauth {
		t.Fatal("the retired refresh token was sent again")
	}
	// The second refresh saved: the file holds the newest set now, so
	// another process refreshes from it without trouble.
	other, err := Open(st.path, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	c.Add(time.Hour)
	other.SetClock(c.Now)
	other.SetHTTPClient(st.client)
	if err := other.Refresh(context.Background(), h.ID, nil); err != nil {
		t.Fatalf("a second process refreshing from the file: %v", err)
	}
}

// A needs-reauth mark whose save failed stays in effect across the next
// reload: the provider already refused this grant, so reading the file
// back would send the refused refresh token again. The save failure
// itself is reported, not dropped.
func TestOAuth2UnsavedReauthMarkSurvivesTheNextReload(t *testing.T) {
	st, srv, c := oauthStore(t)
	h, err := st.AddOAuth2(context.Background(), "docs", grant(srv), srv.Browser)
	if err != nil {
		t.Fatal(err)
	}
	srv.RevokeAll()
	c.Add(time.Hour)
	dir := filepath.Dir(st.path)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	var seen []Refreshed
	err = st.Refresh(context.Background(), h.ID, func(r Refreshed) { seen = append(seen, r) })
	if chmodErr := os.Chmod(dir, 0o700); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	if err == nil || !strings.Contains(err.Error(), "nodwyn credential login "+h.ID) {
		t.Fatalf("want a re-authorize denial, got %v", err)
	}
	if len(seen) != 1 || seen[0].Err == nil || !strings.Contains(seen[0].Err.Error(), "keychain: write") {
		// Not fatal: the reload half below must run on the unfixed code too.
		t.Errorf("the failed save of the mark is reported: %+v", seen)
	}
	// Another process writes the file, so the next refresh rereads it.
	// The mark must survive the reload: the refused grant is not tried
	// again. The report stream shows the attempt (the provider fake
	// counts only refreshes it accepts, so its counter cannot).
	other, err := Open(st.path, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Add("notes", []byte("secret")); err != nil {
		t.Fatal(err)
	}
	var again []Refreshed
	err = st.Refresh(context.Background(), h.ID, func(r Refreshed) { again = append(again, r) })
	if err == nil || len(again) != 0 {
		t.Fatalf("the refused grant was tried again after the reload: %v, %+v", err, again)
	}
	if info, _ := st.Info(h.ID); !info.NeedsReauth {
		t.Fatal("not marked needs-reauth after the reload")
	}
	// Re-authorizing clears the mark here and in the file.
	if err := st.Reauthorize(context.Background(), h.ID, srv.Browser); err != nil {
		t.Fatal(err)
	}
	other2, err := Open(st.path, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := other2.Info(h.ID); info.NeedsReauth {
		t.Fatal("the re-authorized credential is still marked")
	}
}

// sameRTProvider is a provider that re-issues one refresh token on every
// grant, so a test can represent a sign-in that keeps the refresh token.
type sameRTProvider struct {
	*httptest.Server
	mu      sync.Mutex
	revoked bool
	n       int
}

func newSameRTProvider(t *testing.T) *sameRTProvider {
	t.Helper()
	p := &sameRTProvider{}
	mux := http.NewServeMux()
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		redirect, err := url.Parse(q.Get("redirect_uri"))
		if err != nil {
			http.Error(w, "bad redirect_uri", http.StatusBadRequest)
			return
		}
		query := redirect.Query()
		query.Set("state", q.Get("state"))
		query.Set("code", "code")
		redirect.RawQuery = query.Encode()
		http.Redirect(w, r, redirect.String(), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad token request", http.StatusBadRequest)
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		refuse := func() {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
		}
		if r.PostForm.Get("client_id") != "client" {
			refuse()
			return
		}
		switch r.PostForm.Get("grant_type") {
		case "authorization_code":
			p.revoked = false
		case "refresh_token":
			if p.revoked || r.PostForm.Get("refresh_token") != "rt-fixed" {
				refuse()
				return
			}
		default:
			refuse()
			return
		}
		p.n++
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  fmt.Sprintf("access-%d", p.n),
			"token_type":    "Bearer",
			"expires_in":    3600,
			"refresh_token": "rt-fixed",
		})
	})
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Server.Close)
	return p
}

func (p *sameRTProvider) grant() Grant {
	return Grant{Profile: Custom(p.URL+"/authorize", p.URL+"/token", ""), ClientID: "client"}
}

func (p *sameRTProvider) browser(raw string) error {
	go func() {
		resp, err := http.Get(raw)
		if err == nil {
			resp.Body.Close()
		}
	}()
	return nil
}

func (p *sameRTProvider) revokeAll() {
	p.mu.Lock()
	p.revoked = true
	p.mu.Unlock()
}

// A sign-in again wins over another process's unsaved needs-reauth mark,
// even when the provider re-issues the same refresh token: the new access
// token and expiry make the file a different token set.
func TestLoginAgainBeatsAnUnsavedReauthMark(t *testing.T) {
	srv := newSameRTProvider(t)
	st := newStore(t, []byte("pass"))
	c := &clock{now: time.Now()}
	st.SetClock(c.Now)
	h, err := st.AddOAuth2(context.Background(), "docs", srv.grant(), srv.browser)
	if err != nil {
		t.Fatal(err)
	}
	srv.revokeAll()
	c.Add(time.Hour)
	dir := filepath.Dir(st.path)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	err = st.Refresh(context.Background(), h.ID, nil)
	if chmodErr := os.Chmod(dir, 0o700); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	if err == nil {
		t.Skip("the directory stayed writable (running as root?)")
	}
	if info, _ := st.Info(h.ID); !info.NeedsReauth {
		t.Fatal("the refused refresh was not marked")
	}
	other, err := Open(st.path, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	other.SetClock(c.Now)
	other.SetHTTPClient(st.client)
	if err := other.Reauthorize(context.Background(), h.ID, srv.browser); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Add("notes", []byte("secret")); err != nil {
		t.Fatal(err)
	}
	if info, _ := other.Info(h.ID); info.NeedsReauth {
		t.Fatal("the sign-in itself is marked")
	}
	if info, _ := st.Info(h.ID); info.NeedsReauth {
		// Not fatal: the next save must not publish the stale mark either.
		t.Errorf("the sign-in was undone by the other process's unsaved mark")
	}
	if _, err := st.Add("notes2", []byte("secret")); err != nil {
		t.Fatal(err)
	}
	again, err := Open(st.path, []byte("pass"))
	if err != nil {
		t.Fatal(err)
	}
	if info, _ := again.Info(h.ID); info.NeedsReauth {
		t.Errorf("the next save published the stale mark")
	}
}

// Two refreshes whose saves both fail must keep the file version the first
// one recorded. Recording the restored in-memory set instead loses the newest
// token set on the next reload and sends the retired refresh token again.
func TestOAuth2RepeatedUnsavedRefreshesKeepTheFileVersion(t *testing.T) {
	st, srv, c := oauthStore(t)
	srv.SetRotate(true)
	h, err := st.AddOAuth2(context.Background(), "docs", grant(srv), srv.Browser)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(st.path)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Errorf("restoring the directory: %v", err)
		}
	})
	c.Add(time.Hour)
	err = st.Refresh(context.Background(), h.ID, nil)
	if err == nil {
		t.Skip("the directory stayed writable (running as root?)")
	}
	if !strings.Contains(err.Error(), "keychain: write") {
		t.Fatalf("the first refresh did not reach the failed save: %v", err)
	}
	c.Add(time.Hour)
	err = st.Refresh(context.Background(), h.ID, nil)
	if !strings.Contains(err.Error(), "keychain: write") {
		t.Fatalf("the second refresh did not reach the failed save: %v", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	c.Add(time.Hour)
	if err := st.Refresh(context.Background(), h.ID, nil); err != nil {
		t.Fatalf("the newest unsaved set was lost on the next reload: %v", err)
	}
	if info, _ := st.Info(h.ID); info.NeedsReauth {
		t.Fatal("the retired refresh token was sent again")
	}
}

// Reopen replaces the entries from the file; pending state must be restored
// onto them just as it is after any other reload, or the next direct use sees
// the file's older token instead of the unsaved newer one.
func TestReopenKeepsAnUnsavedRefreshInEffect(t *testing.T) {
	st, srv, c := oauthStore(t)
	srv.SetRotate(true)
	h, err := st.AddOAuth2(context.Background(), "docs", grant(srv), srv.Browser)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(st.path)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	c.Add(time.Hour)
	err = st.Refresh(context.Background(), h.ID, nil)
	if chmodErr := os.Chmod(dir, 0o700); chmodErr != nil {
		t.Fatal(chmodErr)
	}
	if err == nil {
		t.Skip("the directory stayed writable (running as root?)")
	}
	want, err := st.secret(h.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Reopen([]byte("pass")); err != nil {
		t.Fatal(err)
	}
	got, err := st.secret(h.ID)
	if err != nil {
		t.Fatalf("the unsaved set was lost across Reopen: %v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("Reopen returned the file's older token %q, want %q", got, want)
	}
}

// One class names one credential: a second would never be sent, since a
// lookup by class finds the first (P2-006).
func TestAddRefusesABadOrTakenClass(t *testing.T) {
	st := newStore(t, []byte("pass"))
	if _, err := st.Add("github", []byte("one")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Add("github", []byte("two")); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("a second credential of one class: %v", err)
	}
	for _, class := range []string{"", "bad class!", "-leading"} {
		if _, err := st.Add(class, []byte("x")); err == nil {
			t.Fatalf("class %q was accepted", class)
		}
	}
	if st.Count() != 1 {
		t.Fatalf("count %d, want 1", st.Count())
	}
}

// A passphrase changed by another process leaves this store stale: it says
// so, and Reopen with the new passphrase makes it work again (P2-003).
func TestReopenAfterThePassphraseChangedElsewhere(t *testing.T) {
	st := newStore(t, []byte("old pass"))
	if _, err := st.Add("github", []byte("one")); err != nil {
		t.Fatal(err)
	}
	if st.Stale() {
		t.Fatal("a store nobody changed is stale")
	}
	other, err := Open(st.path, []byte("old pass"))
	if err != nil {
		t.Fatal(err)
	}
	if err := other.SetPassphrase([]byte("new pass")); err != nil {
		t.Fatal(err)
	}
	if !st.Stale() {
		t.Fatal("a store whose passphrase changed elsewhere is not stale")
	}
	if _, err := st.Add("other", []byte("two")); err == nil {
		t.Fatal("a stale store changed the keychain")
	}
	if err := st.Reopen([]byte("old pass")); err == nil {
		t.Fatal("the old passphrase reopened it")
	}
	if err := st.Reopen([]byte("new pass")); err != nil {
		t.Fatal(err)
	}
	if st.Stale() {
		t.Fatal("still stale after Reopen")
	}
	if _, err := st.Add("other", []byte("two")); err != nil {
		t.Fatalf("add after Reopen: %v", err)
	}
	if st.Count() != 2 {
		t.Fatalf("count %d, want 2", st.Count())
	}
}
