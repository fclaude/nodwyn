package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/BurntSushi/toml"
)

// Devices remembers the browsers paired from other machines (ADR 30), the
// passkeys their person signs in with and the invitations not yet used
// (amended 2026-10-17). A token or an invitation's code is stored only as
// its SHA-256 and a passkey only as its public key, so the file cannot pair
// a browser.
//
// The bridge and nodwyn devices write it, as the user, in the config
// directory (0700). A task's file tools never reach that directory
// (prim.Options.Private), and a command a person approved already runs as
// them, so whoever can write the file can do what it grants without it.
type Devices struct {
	path string
	mu   sync.Mutex
}

// Device is one paired browser.
type Device struct {
	Name     string    `toml:"name" json:"name"`
	Hash     string    `toml:"token_sha256" json:"-"`
	Paired   time.Time `toml:"paired" json:"paired"`
	LastSeen time.Time `toml:"last_seen" json:"last_seen"`
	// Passkey names the passkey this device's person last proved themself
	// with. A device with one is the person's, and makes this computer's
	// choices; one paired by a plain invitation has none. Check leaves it
	// empty once that passkey is removed, and RemovePasskey clears it in
	// the file.
	Passkey string `toml:"passkey,omitempty" json:"passkey,omitempty"`
	// By is who let it in: the device that invited it, the passkey it
	// signed in with, or the terminal.
	By string `toml:"by,omitempty" json:"by,omitempty"`
	// Host says the device is another nodwyn linked to this one (ADR 54),
	// not a browser. It cannot touch a passkey, so it is offered no setup.
	Host bool `toml:"host,omitempty" json:"host,omitempty"`
	// Owner is a terminal's explicit grant to a linked computer. It does not
	// expire when a passkey is removed, and never grants a passkey touch.
	Owner bool `toml:"owner,omitempty" json:"owner,omitempty"`
	// Push is where its browser is told of a task while its console is
	// closed, once the person turned that on there (ADR 52, amended
	// 2026-12-21). It is part of the device, so whatever forgets the device
	// (a revocation, a new sign-in under its name, 90 days without use)
	// forgets it.
	Push *subscription `toml:"push,omitempty" json:"-"`
}

// person reports authority to manage tasks; only linked computers may hold
// a terminal's owner grant, so it cannot promote an ordinary browser.
func (d Device) person() bool { return d.Passkey != "" || d.Host && d.Owner }

// Passkey is a passkey (WebAuthn) the person registered with this console,
// named after the device that registered it.
type Passkey struct {
	Name      string    `toml:"name" json:"name"`
	ID        string    `toml:"id" json:"-"`         // the credential id, base64url
	PublicKey string    `toml:"public_key" json:"-"` // SubjectPublicKeyInfo DER, base64url
	Added     time.Time `toml:"added" json:"added"`
	By        string    `toml:"by" json:"by"`
	LastUsed  time.Time `toml:"last_used" json:"last_used"`
}

// invite is an invitation not yet used. One that may register a passkey
// comes from the terminal or from a device whose person touched theirs; a
// plain one pairs a device that only answers.
type invite struct {
	Hash    string    `toml:"code_sha256"`
	Expires time.Time `toml:"expires"`
	By      string    `toml:"by"`
	Passkey bool      `toml:"passkey"`
	// Vouch is the passkey the person proved themself with on the device that
	// made an invitation that may register one: another nodwyn that uses it
	// is theirs, as a device signed in with that passkey is (ADR 54).
	Vouch string `toml:"vouch,omitempty"`
}

type deviceFile struct {
	Device  []Device  `toml:"device"`
	Passkey []Passkey `toml:"passkey"`
	Invite  []invite  `toml:"invite"`
}

// DeviceName is what a device may be called: it becomes part of the actor
// recorded with every answer it gives (web:NAME).
var DeviceName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)

// idleLife is how long a device stays signed in without being used. Use
// renews it: its console's every load and connection renews the cookie, and
// Check refuses only a device not seen for this long. A device in use is
// never signed out by a timer (ADR 30, amended 2026-10-17).
const idleLife = 90 * 24 * time.Hour

// inviteLife is how long an invitation waits to be used.
const inviteLife = 10 * time.Minute

// Terminal is who an invitation made by nodwyn devices invite is by.
const Terminal = "terminal"

// OpenDevices uses path (devices.toml in the config directory).
func OpenDevices(path string) *Devices { return &Devices{path: path} }

func (d *Devices) load() (deviceFile, error) {
	var f deviceFile
	_, err := toml.DecodeFile(d.path, &f)
	if errors.Is(err, os.ErrNotExist) {
		return deviceFile{}, nil
	}
	return f, err
}

func (d *Devices) save(f deviceFile) error {
	dir := filepath.Dir(d.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".devices-*")
	if err != nil {
		return err
	}
	_, _ = tmp.WriteString("# Browsers paired with nodwyn from other machines, and the passkeys they sign in with. Revoke with: nodwyn devices revoke NAME\n")
	werr := toml.NewEncoder(tmp).Encode(f)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr, os.Chmod(tmp.Name(), 0o600)); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), d.path)
}

// fileLock holds devices.toml for one change against every process: the
// console, the daemon and `nodwyn devices` each load the whole file, change
// it and save it, and d.mu serialises only this process, so a revocation
// saved from the terminal between a running console's load and its save
// was undone by that save (a review, 2026-11-21). The lock is a file of its
// own beside it, which the atomic rename of a save does not replace.
func (d *Devices) fileLock() (unlock func(), err error) {
	if err := os.MkdirAll(filepath.Dir(d.path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(d.path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

// change loads the file, lets fn change it and saves it, under the lock.
func (d *Devices) change(fn func(f *deviceFile) error) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	unlock, err := d.fileLock()
	if err != nil {
		return err
	}
	defer unlock()
	f, err := d.load()
	if err != nil {
		return err
	}
	if err := fn(&f); err != nil {
		return err
	}
	return d.save(f)
}

func digest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// pair records a device under name in f and returns the token its cookie
// carries. Only the person, with their passkey, replaces a device of the same
// name: an invitation names a new one, since one that took the name of a
// device already paired would lock that device out.
func pair(f *deviceFile, name, by, passkey string, replace bool) (string, error) {
	if !DeviceName.MatchString(name) {
		return "", fmt.Errorf("name the device with lower-case letters, digits, dots or dashes (at most 32)")
	}
	if !replace && slices.ContainsFunc(f.Device, func(x Device) bool { return x.Name == name }) {
		return "", fmt.Errorf("a device named %s is paired already: choose another name, or revoke it first", name)
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	f.Device = slices.DeleteFunc(f.Device, func(x Device) bool { return x.Name == name })
	now := time.Now().UTC().Truncate(time.Second)
	f.Device = append(f.Device, Device{Name: name, Hash: digest(token), Paired: now, LastSeen: now, Passkey: passkey, By: by})
	return token, nil
}

// Check returns the device token belongs to. The file is read on every
// check, so a revocation applies at once: to new requests, and to an open
// console at its next request or recheck. A device not seen for idleLife is
// forgotten instead.
func (d *Devices) Check(token string) (Device, bool) {
	if token == "" {
		return Device{}, false
	}
	want := digest(token)
	d.mu.Lock()
	defer d.mu.Unlock()
	// Check may save (last seen, an idle device dropped), so it holds the
	// file as change does. A file it cannot lock (a read-only directory)
	// is still read, and not saved.
	unlock, lockErr := d.fileLock()
	if lockErr == nil {
		defer unlock()
	}
	save := func(f deviceFile) {
		if lockErr == nil {
			_ = d.save(f)
		}
	}
	f, err := d.load()
	if err != nil {
		return Device{}, false
	}
	for i, x := range f.Device {
		if subtle.ConstantTimeCompare([]byte(x.Hash), []byte(want)) != 1 {
			continue
		}
		now := time.Now().UTC()
		if now.Sub(x.LastSeen) > idleLife {
			f.Device = slices.Delete(f.Device, i, i+1)
			save(f)
			return Device{}, false
		}
		// Last seen is kept to the hour: enough for the idle limit and to
		// spot a stale device, without rewriting the file on every request.
		if now.Sub(x.LastSeen) > time.Hour {
			f.Device[i].LastSeen = now.Truncate(time.Second)
			save(f)
		}
		if !slices.ContainsFunc(f.Passkey, func(p Passkey) bool { return p.Name == x.Passkey }) {
			x.Passkey = ""
		}
		return x, true
	}
	return Device{}, false
}

// List returns the paired devices.
func (d *Devices) List() ([]Device, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f, err := d.load()
	if err != nil {
		return nil, err
	}
	for i := range f.Device {
		if !slices.ContainsFunc(f.Passkey, func(p Passkey) bool { return p.Name == f.Device[i].Passkey }) {
			f.Device[i].Passkey = ""
		}
	}
	return f.Device, nil
}

// Revoke forgets a device; its cookie stops working at its next request.
func (d *Devices) Revoke(name string) error {
	return d.change(func(f *deviceFile) error {
		kept := slices.DeleteFunc(slices.Clone(f.Device), func(x Device) bool { return x.Name == name })
		if len(kept) == len(f.Device) {
			return fmt.Errorf("no paired device is named %q", name)
		}
		f.Device = kept
		return nil
	})
}

// codeAlphabet spells an invitation's code: lower case, without the letters
// most often misread (i, l, o, u), since a code may be typed on a phone.
const codeAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"

// normalCode is a typed code as it was made: lower case, without the dashes
// and spaces it is shown with.
func normalCode(code string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'A' && r <= 'Z':
			return r - 'A' + 'a'
		case r == '-' || r == ' ':
			return -1
		}
		return r
	}, code)
}

// Invite makes an invitation by by, good once within inviteLife, and returns
// its code: 20 characters (100 bits) in groups of four. With passkey, the
// device that uses it may register a passkey.
func (d *Devices) Invite(by string, passkey bool) (string, time.Time, error) {
	return d.invite(by, "", passkey)
}

// InviteAsPerson makes an invitation that may register a passkey, by the
// device by whose person just proved themself with passkey: another nodwyn
// that uses it is the person's (Link).
func (d *Devices) InviteAsPerson(by, passkey string) (string, time.Time, error) {
	return d.invite(by, passkey, true)
}

func (d *Devices) invite(by, vouch string, passkey bool) (string, time.Time, error) {
	var raw [20]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, err
	}
	var code strings.Builder
	for i, b := range raw {
		if i > 0 && i%4 == 0 {
			code.WriteByte('-')
		}
		code.WriteByte(codeAlphabet[int(b)%len(codeAlphabet)])
	}
	expires := time.Now().UTC().Add(inviteLife).Truncate(time.Second)
	err := d.change(func(f *deviceFile) error {
		now := time.Now()
		f.Invite = slices.DeleteFunc(f.Invite, func(x invite) bool { return now.After(x.Expires) })
		f.Invite = append(f.Invite, invite{Hash: digest(normalCode(code.String())), Expires: expires, By: by, Passkey: passkey, Vouch: vouch})
		return nil
	})
	return code.String(), expires, err
}

var errInvite = errors.New("that invitation was already used, has expired or was mistyped: ask for another")

// take removes the live invitation with code from f and returns it.
func take(f *deviceFile, code string) (invite, error) {
	want := digest(normalCode(code))
	now := time.Now()
	for i, x := range f.Invite {
		if subtle.ConstantTimeCompare([]byte(x.Hash), []byte(want)) == 1 {
			f.Invite = slices.Delete(f.Invite, i, i+1)
			if now.After(x.Expires) {
				return invite{}, errInvite
			}
			return x, nil
		}
	}
	return invite{}, errInvite
}

// Invited reports whether code is a live invitation, and whether it may
// register a passkey, without using it.
func (d *Devices) Invited(code string) (ok, passkey bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f, err := d.load()
	if err != nil {
		return false, false
	}
	x, err := take(&f, code)
	return err == nil, x.Passkey
}

// Join uses an invitation to pair a device named name, which only answers,
// and returns its token.
func (d *Devices) Join(code, name string) (string, error) {
	var token string
	err := d.change(func(f *deviceFile) error {
		x, err := take(f, code)
		if err != nil {
			return err
		}
		token, err = pair(f, name, x.By, "", false)
		return err
	})
	return token, err
}

// Link pairs another nodwyn. A terminal's owner invitation grants ownership
// directly; one confirmed with a passkey remains tied to that key. Restricted
// invitations grant tasks-only access. Owner links require a secure transport.
func (d *Devices) Link(code, name string, secure bool) (string, error) {
	var token string
	err := d.change(func(f *deviceFile) error {
		x, err := take(f, code)
		if err != nil {
			return err
		}
		vouch := ""
		owner := x.By == Terminal && x.Passkey && x.Vouch == ""
		if secure && x.Passkey && x.Vouch != "" && slices.ContainsFunc(f.Passkey, func(p Passkey) bool { return p.Name == x.Vouch }) {
			vouch = x.Vouch
		}
		if !secure && (owner || x.Vouch != "") {
			return errors.New("owner access needs an https address (or loopback on this computer)")
		}
		if token, err = pair(f, name, x.By, vouch, false); err != nil {
			return err
		}
		f.Device[len(f.Device)-1].Host = true
		f.Device[len(f.Device)-1].Owner = owner
		return nil
	})
	return token, err
}

// Authorise grants an existing link owner access without replacing its token.
// The terminal passes no passkey; the console passes the key just confirmed.
func (d *Devices) Authorise(name, passkey string) error {
	return d.change(func(f *deviceFile) error {
		if passkey != "" && !slices.ContainsFunc(f.Passkey, func(p Passkey) bool { return p.Name == passkey }) {
			return errors.New("that passkey is no longer registered")
		}
		for i := range f.Device {
			if f.Device[i].Name != name {
				continue
			}
			if !f.Device[i].Host {
				return errors.New("owner access is granted here only to a linked computer")
			}
			f.Device[i].Owner = passkey == ""
			f.Device[i].Passkey = passkey
			return nil
		}
		return fmt.Errorf("no linked computer is named %q", name)
	})
}

// Register uses an invitation that may register a passkey: the passkey key,
// named after the device, and the device signed in with it. It returns the
// device's token.
func (d *Devices) Register(code, name string, key Passkey) (string, error) {
	var token string
	err := d.change(func(f *deviceFile) error {
		x, err := take(f, code)
		if err != nil {
			return err
		}
		if !x.Passkey {
			return errors.New("this invitation pairs a device that answers, without a passkey")
		}
		// A failure leaves the file as it was, the invitation in it.
		if slices.ContainsFunc(f.Passkey, func(p Passkey) bool { return p.Name == name }) {
			return fmt.Errorf("a passkey named %s is registered already: choose another name, or remove it first", name)
		}
		// A device still naming this passkey proved a key removed earlier:
		// the name is free only because that key is gone, so the new key
		// must not give the device the person's authority back. The device
		// paired below proves this key.
		for i := range f.Device {
			if f.Device[i].Passkey == name {
				f.Device[i].Passkey = ""
			}
		}
		if token, err = pair(f, name, x.By, name, false); err != nil {
			return err
		}
		now := time.Now().UTC().Truncate(time.Second)
		key.Name, key.By, key.Added, key.LastUsed = name, x.By, now, now
		f.Passkey = append(slices.DeleteFunc(f.Passkey, func(p Passkey) bool { return p.ID == key.ID }), key)
		return nil
	})
	return token, err
}

// Passkeys returns the registered passkeys.
func (d *Devices) Passkeys() ([]Passkey, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f, err := d.load()
	return f.Passkey, err
}

// used marks passkey as just used in f.
func used(f *deviceFile, passkey string) error {
	for i := range f.Passkey {
		if f.Passkey[i].Name == passkey {
			f.Passkey[i].LastUsed = time.Now().UTC().Truncate(time.Second)
			return nil
		}
	}
	return fmt.Errorf("no passkey is named %q", passkey)
}

// SignIn pairs a device named name whose person just proved themself with
// passkey, replacing one of that name, and returns its token.
func (d *Devices) SignIn(name, passkey string) (string, error) {
	var token string
	err := d.change(func(f *deviceFile) error {
		if err := used(f, passkey); err != nil {
			return err
		}
		var err error
		token, err = pair(f, name, "passkey:"+passkey, passkey, true)
		return err
	})
	return token, err
}

// Touched records that device's person just proved themself with passkey:
// a device paired without one is the person's from now on.
func (d *Devices) Touched(device, passkey string) error {
	return d.change(func(f *deviceFile) error {
		if err := used(f, passkey); err != nil {
			return err
		}
		for i := range f.Device {
			if f.Device[i].Name == device {
				f.Device[i].Passkey = passkey
				return nil
			}
		}
		return fmt.Errorf("no paired device is named %q", device)
	})
}

// RemovePasskey forgets a passkey, such as one on a phone that was lost:
// it signs nothing in from then on, and the devices it signed in only
// answer. The last one stays, since without it only the terminal could let
// the person in again: register another first.
func (d *Devices) RemovePasskey(name string) error {
	return d.change(func(f *deviceFile) error {
		kept := slices.DeleteFunc(slices.Clone(f.Passkey), func(p Passkey) bool { return p.Name == name })
		switch {
		case len(kept) == len(f.Passkey):
			return fmt.Errorf("no passkey is named %q", name)
		case len(kept) == 0:
			return errors.New("this is the only passkey: invite a device to register another first, or nodwyn devices invite on the server lets you in again")
		}
		f.Passkey = kept
		// The devices it signed in only answer now, and the file must not
		// keep their reference to the removed name: a passkey registered
		// later under the same name would otherwise give them the person's
		// authority back without proving that key.
		for i := range f.Device {
			if f.Device[i].Passkey == name {
				f.Device[i].Passkey = ""
			}
		}
		return nil
	})
}
