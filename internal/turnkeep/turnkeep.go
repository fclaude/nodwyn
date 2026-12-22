// Package turnkeep keeps a folder as it was before each turn of a task, so a
// turn can be undone where git is not the undo (ADR 65, amended 2026-12-21).
// A folder of documents has no repository, and running git in one is no
// answer: on a Mac without the developer tools it opens an installer.
//
// A store is a directory of nodwyn's own: the contents of files, each once,
// by their SHA-256, and for each turn a manifest that says which file had
// which. A file whose size, times and inode are those of the last manifest is
// not read again, and on macOS a copy is a clone, which takes no space until
// one of the two changes.
//
// What a store does not keep it says it does not: a manifest names what was
// there and was passed over (a credential file, one too large, a folder that
// is a repository of its own), and restoring never removes or rewrites those.
package turnkeep

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

// The most a store keeps of a folder. A folder past the last two is not kept
// at all: half a folder put back is worse than none.
var (
	maxFile  int64 = 256 << 20
	maxTotal int64 = 2 << 30
	maxFiles       = 50000
)

// Kept is how long a turn is kept: long enough to undo one from last week,
// and no longer, since it is a copy of the person's files.
const Kept = 14 * 24 * time.Hour

// ErrTooLarge is Take's answer for a folder past the limits.
var ErrTooLarge = errors.New("the folder is too large to keep before each turn")

// ErrNotKept is the answer for a turn the store does not have.
var ErrNotKept = errors.New("the turn is not kept")

// Store is a folder's store. Dir is nodwyn's, never in the folder.
type Store struct{ Dir string }

// Folder is the folder a store keeps, and what of it is not to be read: Deny
// reports a path (relative, slash-separated) that is credential material.
type Folder struct {
	Root string
	Deny func(rel string) bool
}

const (
	kindFile = "f"
	kindLink = "l"
	kindDir  = "d"
)

type entry struct {
	Path  string      `json:"p"`
	Kind  string      `json:"k"`
	Hash  string      `json:"h,omitempty"`
	Link  string      `json:"l,omitempty"`
	Size  int64       `json:"s,omitempty"`
	Mode  fs.FileMode `json:"m,omitempty"`
	MTime int64       `json:"t,omitempty"`
	CTime int64       `json:"c,omitempty"`
	Inode uint64      `json:"i,omitempty"`
}

type manifest struct {
	Taken   int64    `json:"taken"`
	Entries []entry  `json:"entries"`
	Skipped []string `json:"skipped,omitempty"` // a folder ends in a slash
}

// passedOver are folders a program makes again, and a Mac's own notes on a
// folder: large, or changed by looking.
var passedOver = []string{"node_modules", ".venv", "__pycache__", ".DS_Store", ".Trash"}

// ownCopies are what nodwyn writes in the folder for itself: a file's contents
// before each write (ADR 22) and what was attached. They are nobody's change,
// and an undo that took them would take a file's history with the turn, so a
// look does not see them at all, where what it passes over is said.
var ownCopies = []string{".nodwyn/versions", ".nodwyn/attachments"}

func (m *manifest) skipped(rel string) bool {
	return slices.ContainsFunc(m.Skipped, func(s string) bool {
		return s == rel || strings.HasSuffix(s, "/") && strings.HasPrefix(rel+"/", s)
	})
}

func (m *manifest) byPath() map[string]entry {
	out := make(map[string]entry, len(m.Entries))
	for _, e := range m.Entries {
		out[e.Path] = e
	}
	return out
}

// lock holds the store against another task of the folder, in this process or
// another, whose sweep would remove contents this one has just written.
func (s Store) lock() (func(), error) {
	if err := os.MkdirAll(filepath.Join(s.Dir, "objects"), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(s.Dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		if err = unix.Flock(int(f.Fd()), unix.LOCK_EX); err != unix.EINTR {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

func (s Store) object(hash string) string {
	return filepath.Join(s.Dir, "objects", hash[:2], hash)
}

// turnFile is a turn's manifest. A task's id and a turn's name are the
// host's; a name with a separator is refused all the same.
func (s Store) turnFile(task, name string) (string, error) {
	for _, part := range []string{task, name} {
		if part == "" || part != filepath.Base(part) || strings.HasPrefix(part, ".") {
			return "", fmt.Errorf("turnkeep: bad name %q", part)
		}
	}
	return filepath.Join(s.Dir, "tasks", task, name+".json"), nil
}

func readManifest(file string) (*manifest, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("turnkeep: %s: %w", filepath.Base(file), err)
	}
	return &m, nil
}

func (s Store) read(task, name string) (*manifest, error) {
	file, err := s.turnFile(task, name)
	if err != nil {
		return nil, err
	}
	m, err := readManifest(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotKept
	}
	return m, err
}

// Has reports whether the turn is kept.
func (s Store) Has(task, name string) bool {
	_, err := s.read(task, name)
	return err == nil
}

// Taken is when the turn was kept.
func (s Store) Taken(task, name string) (time.Time, error) {
	m, err := s.read(task, name)
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(0, m.Taken), nil
}

// Turns are the names kept for a task.
func (s Store) Turns(task string) []string {
	entries, _ := os.ReadDir(filepath.Join(s.Dir, "tasks", task))
	var names []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".json"); ok {
			names = append(names, name)
		}
	}
	return names
}

func writeManifest(file string, m *manifest) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".tmp-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(raw); err == nil {
		err = tmp.Close()
	} else {
		tmp.Close()
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}

// Take keeps the folder as it is now as the task's turn name.
func (s Store) Take(ctx context.Context, folder Folder, task, name string) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	_, err = s.take(ctx, folder, task, name)
	return err
}

func (s Store) take(ctx context.Context, folder Folder, task, name string) (*manifest, error) {
	file, err := s.turnFile(task, name)
	if err != nil {
		return nil, err
	}
	latest := filepath.Join(s.Dir, "latest.json")
	m, err := s.look(ctx, folder, latest, true)
	if err != nil {
		return nil, err
	}
	if err := writeManifest(file, m); err != nil {
		return nil, err
	}
	return m, writeManifest(latest, m)
}

// look reads the folder: its files' hashes, taken from the last manifest for
// a file that has not changed since, and with keep their contents into the
// store.
func (s Store) look(ctx context.Context, folder Folder, latest string, keep bool) (*manifest, error) {
	m := &manifest{Taken: time.Now().UnixNano()}
	known := map[string]entry{}
	// A file changed as the last manifest was made can have the times it
	// recorded: only one older than that by a second is taken as unchanged.
	var settled int64
	if last, err := readManifest(latest); err == nil {
		known, settled = last.byPath(), last.Taken-int64(time.Second)
	}
	root, err := os.OpenRoot(folder.Root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var total int64
	var fresh []int // the entries whose files are to be read
	err = fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if rel == "." {
			return err
		}
		if err != nil {
			// A folder that cannot be read is there and is not kept.
			m.Skipped = append(m.Skipped, rel+"/")
			return fs.SkipDir
		}
		if d.IsDir() && slices.Contains(ownCopies, rel) {
			return fs.SkipDir
		}
		if len(m.Entries)+len(m.Skipped) >= maxFiles {
			return fmt.Errorf("%w: it holds more than %d files", ErrTooLarge, maxFiles)
		}
		skip := func() error {
			if d.IsDir() {
				m.Skipped = append(m.Skipped, rel+"/")
				return fs.SkipDir
			}
			m.Skipped = append(m.Skipped, rel)
			return nil
		}
		if slices.Contains(passedOver, d.Name()) || folder.Deny != nil && folder.Deny(rel) {
			return skip()
		}
		info, err := d.Info()
		if err != nil {
			return nil // gone since the folder was listed
		}
		e := entry{Path: rel, Mode: info.Mode().Perm()}
		switch {
		case d.IsDir():
			if _, err := root.Lstat(path.Join(rel, ".git")); err == nil {
				return skip() // git is its undo
			}
			e.Kind = kindDir
		case info.Mode()&fs.ModeSymlink != 0:
			e.Kind = kindLink
			if e.Link, err = root.Readlink(rel); err != nil {
				return skip()
			}
		case info.Mode().IsRegular():
			if info.Size() > maxFile {
				return skip()
			}
			if total += info.Size(); total > maxTotal {
				return fmt.Errorf("%w: it holds more than %d GB", ErrTooLarge, maxTotal>>30)
			}
			e.Kind, e.Size, e.MTime = kindFile, info.Size(), info.ModTime().UnixNano()
			e.CTime, e.Inode = changeTime(info)
			if k, ok := known[rel]; ok && k.Kind == kindFile && k.Size == e.Size && k.MTime == e.MTime && k.CTime == e.CTime && k.Inode == e.Inode &&
				max(e.CTime, e.MTime) < settled && (!keep || exists(s.object(k.Hash))) {
				e.Hash = k.Hash
				break
			}
			fresh = append(fresh, len(m.Entries))
		default:
			return skip()
		}
		m.Entries = append(m.Entries, e)
		return nil
	})
	if err != nil {
		return nil, err
	}
	// Several at once: the first look at a folder reads all of it, while the
	// person's message waits.
	failed := make([]error, len(fresh))
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(readers, len(fresh)) {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= len(fresh) {
					return
				}
				e := &m.Entries[fresh[i]]
				if failed[i] = ctx.Err(); failed[i] == nil {
					e.Hash, failed[i] = s.hash(root, e.Path, keep)
				}
			}
		})
	}
	wg.Wait()
	for i, err := range failed {
		switch {
		case err == nil:
		case errors.Is(err, fs.ErrPermission), errors.Is(err, fs.ErrNotExist):
			m.Skipped = append(m.Skipped, m.Entries[fresh[i]].Path)
		default:
			return nil, err
		}
	}
	m.Entries = slices.DeleteFunc(m.Entries, func(e entry) bool { return e.Kind == kindFile && e.Hash == "" })
	return m, nil
}

// readers is how many files are read at once, and small the size up to which
// a file is read whole and written once.
const (
	readers = 8
	small   = 1 << 20
)

func exists(file string) bool {
	_, err := os.Stat(file)
	return err == nil
}

// hash reads a file of the folder and, with keep, puts its content in the
// store. The content is copied first and the copy read, so what the manifest
// names is what was kept even if a program writes the file meanwhile.
func (s Store) hash(root *os.Root, rel string, keep bool) (string, error) {
	in, err := root.Open(rel)
	if err != nil {
		return "", err
	}
	defer func() { in.Close() }()
	if info, err := in.Stat(); err == nil && keep && info.Size() <= small {
		raw, err := io.ReadAll(io.LimitReader(in, 2*small))
		if err != nil {
			return "", err
		}
		h := sha256.Sum256(raw)
		return s.place(hex.EncodeToString(h[:]), func(tmp string) error { return os.WriteFile(tmp, raw, 0o600) })
	}
	var tmp string
	if keep {
		dir, err := os.MkdirTemp(filepath.Join(s.Dir, "objects"), ".new-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(dir)
		tmp = filepath.Join(dir, "file")
		if cloneFile(in, tmp) != nil {
			if err := copyOut(in, tmp); err != nil {
				return "", err
			}
		}
		if err := os.Chmod(tmp, 0o600); err != nil {
			return "", err
		}
		kept, err := os.Open(tmp)
		if err != nil {
			return "", err
		}
		in.Close()
		in = kept
	}
	h := sha256.New()
	if _, err := io.Copy(h, in); err != nil {
		return "", err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if !keep {
		return sum, nil
	}
	return s.place(sum, func(to string) error { return os.Rename(tmp, to) })
}

// place puts a content in the store under its hash, whole or not at all,
// unless it is there: write makes it at a name of its own.
func (s Store) place(sum string, write func(tmp string) error) (string, error) {
	if exists(s.object(sum)) {
		return sum, nil
	}
	if err := os.MkdirAll(filepath.Dir(s.object(sum)), 0o700); err != nil {
		return "", err
	}
	tmp := s.object(sum) + "." + rand.Text()
	defer os.Remove(tmp)
	if err := write(tmp); err != nil {
		return "", err
	}
	return sum, os.Rename(tmp, s.object(sum))
}

func copyOut(in io.Reader, to string) error {
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// same reports whether two entries are the same thing, whenever it was
// written.
func same(a, b entry) bool {
	return a.Kind == b.Kind && a.Hash == b.Hash && a.Link == b.Link && (a.Kind == kindLink || a.Mode == b.Mode)
}

// Restore puts the folder back as it was at the turn name: what changed since
// is written back, what was added is removed. The folder as it is now is kept
// first as undone, so this can itself be undone. It returns the paths it
// changed, and those it left because they were there at the turn and were not
// kept. An error in one file does not stop the others: they are done, and the
// error says which was not.
func (s Store) Restore(ctx context.Context, folder Folder, task, name, undone string) (changed, left []string, err error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, nil, err
	}
	defer unlock()
	then, err := s.read(task, name)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range then.Entries {
		if e.Kind == kindFile && !exists(s.object(e.Hash)) {
			return nil, nil, fmt.Errorf("the kept copy of %s is missing", e.Path)
		}
	}
	now, err := s.take(ctx, folder, task, undone)
	if err != nil {
		return nil, nil, fmt.Errorf("keeping the folder before the undo: %w", err)
	}
	root, err := os.OpenRoot(folder.Root)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	was, is := then.byPath(), now.byPath()
	var failed []error
	note := func(rel string, err error) {
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", rel, err))
		} else {
			changed = append(changed, rel)
		}
	}
	// What is there now and was not, deepest first, so a folder is empty when
	// its turn comes. One that is not stays: it holds what was left.
	for _, e := range slices.Backward(now.Entries) {
		old, ok := was[e.Path]
		if ok && old.Kind == e.Kind {
			continue
		}
		if !ok && then.skipped(e.Path) {
			if e.Kind != kindDir {
				left = append(left, e.Path)
			}
			continue
		}
		if err := root.Remove(e.Path); e.Kind != kindDir && !errors.Is(err, fs.ErrNotExist) {
			note(e.Path, err)
		}
	}
	// What the turn made and a look passes over (a node_modules) stays too.
	for _, rel := range now.Skipped {
		if _, ok := was[strings.TrimSuffix(rel, "/")]; !ok && !then.skipped(strings.TrimSuffix(rel, "/")) {
			left = append(left, rel)
		}
	}
	var dirs []entry // given their modes last: one may refuse writes
	for _, e := range then.Entries {
		if now, ok := is[e.Path]; ok && same(now, e) {
			continue
		}
		switch e.Kind {
		case kindDir:
			dirs = append(dirs, e)
			err := root.Mkdir(e.Path, 0o700)
			if errors.Is(err, fs.ErrExist) {
				err = root.Chmod(e.Path, e.Mode|0o700)
			}
			if err != nil {
				failed = append(failed, fmt.Errorf("%s: %w", e.Path, err))
			}
		case kindLink:
			root.Remove(e.Path)
			note(e.Path, root.Symlink(e.Link, e.Path))
		case kindFile:
			note(e.Path, s.putBack(root, e))
		}
	}
	for _, e := range slices.Backward(dirs) {
		if err := root.Chmod(e.Path, e.Mode); err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", e.Path, err))
		}
	}
	slices.Sort(changed)
	slices.Sort(left)
	return changed, left, errors.Join(failed...)
}

// putBack writes a file beside its place and moves it there, so a failure
// leaves the file that was there. Everything goes through root, which a link
// planted meanwhile cannot lead out of the folder.
func (s Store) putBack(root *os.Root, e entry) error {
	in, err := os.Open(s.object(e.Hash))
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := path.Join(path.Dir(e.Path), ".nodwyn-undo-"+e.Hash[:12])
	out, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = io.Copy(out, in)
	if err = cmp.Or(err, out.Chmod(e.Mode)); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	at := time.Unix(0, e.MTime)
	if err := root.Chtimes(tmp, at, at); err != nil {
		return err
	}
	return root.Rename(tmp, e.Path)
}

// Change is a file that differs between a turn and now: Status is "A", "M" or
// "D".
type Change struct{ Path, Status string }

// Changes lists the files that differ from the turn, by path. A file the turn
// passed over is not listed: whether it changed is not known.
func (s Store) Changes(ctx context.Context, folder Folder, task, name string) ([]Change, error) {
	then, err := s.read(task, name)
	if err != nil {
		return nil, err
	}
	now, err := s.look(ctx, folder, filepath.Join(s.Dir, "latest.json"), false)
	if err != nil {
		return nil, err
	}
	was, is := then.byPath(), now.byPath()
	var out []Change
	for _, e := range now.Entries {
		if old, ok := was[e.Path]; e.Kind != kindDir && !(ok && old.Kind != kindDir) && !then.skipped(e.Path) {
			out = append(out, Change{e.Path, "A"})
		} else if ok && e.Kind != kindDir && old.Kind != kindDir && !same(old, e) {
			out = append(out, Change{e.Path, "M"})
		}
	}
	for _, e := range then.Entries {
		cur, ok := is[e.Path]
		if e.Kind == kindDir || ok && cur.Kind != kindDir || now.skipped(e.Path) {
			continue
		}
		out = append(out, Change{e.Path, "D"})
	}
	slices.SortFunc(out, func(a, b Change) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

// State names what the folder holds now: the same for the same files, whatever
// their times. It keeps nothing, and a store with no Dir may be asked too; what
// a look passes over is not in it.
func (s Store) State(ctx context.Context, folder Folder) (string, error) {
	latest := ""
	if s.Dir != "" {
		latest = filepath.Join(s.Dir, "latest.json")
	}
	m, err := s.look(ctx, folder, latest, false)
	if err != nil {
		return "", err
	}
	sum := sha256.New()
	for _, e := range m.Entries {
		fmt.Fprintf(sum, "%q %s %o %s %q\n", e.Path, e.Kind, e.Mode, e.Hash, e.Link)
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// Content is a file as it was at the turn, when it was a file of at most
// limit bytes; ok is false for anything else.
func (s Store) Content(task, name, rel string, limit int64) (content []byte, ok bool) {
	m, err := s.read(task, name)
	if err != nil {
		return nil, false
	}
	e, found := m.byPath()[rel]
	if !found || e.Kind != kindFile || e.Size > limit {
		return nil, false
	}
	content, err = os.ReadFile(s.object(e.Hash))
	return content, err == nil
}

// DeleteTask forgets a task's turns in every store under projects, and what
// only they held.
func DeleteTask(projects, task string) error {
	return eachStore(projects, func(s Store) error {
		if _, err := s.turnFile(task, "0"); err != nil {
			return err
		}
		dir := filepath.Join(s.Dir, "tasks", task)
		if !exists(dir) {
			return nil
		}
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
		return s.sweep()
	})
}

// Prune forgets the turns kept longer than Kept in every store under
// projects, and what only they held.
func Prune(projects string, now time.Time) error {
	return eachStore(projects, func(s Store) error {
		old := false
		files, _ := filepath.Glob(filepath.Join(s.Dir, "tasks", "*", "*.json"))
		for _, file := range files {
			if info, err := os.Stat(file); err == nil && now.Sub(info.ModTime()) > Kept {
				old = true
				if err := os.Remove(file); err != nil {
					return err
				}
				os.Remove(filepath.Dir(file)) // the task's folder, once empty
			}
		}
		if !old {
			return nil
		}
		return s.sweep()
	})
}

func eachStore(projects string, do func(Store) error) error {
	dirs, _ := filepath.Glob(filepath.Join(projects, "*", "turns"))
	var failed []error
	for _, dir := range dirs {
		s := Store{Dir: dir}
		unlock, err := s.lock()
		if err != nil {
			failed = append(failed, err)
			continue
		}
		failed = append(failed, do(s))
		unlock()
	}
	return errors.Join(failed...)
}

// sweep removes the contents no manifest names. With no turn left the last
// manifest goes too: it lists the folder's files.
func (s Store) sweep() error {
	used := map[string]bool{}
	files, _ := filepath.Glob(filepath.Join(s.Dir, "tasks", "*", "*.json"))
	for _, file := range files {
		m, err := readManifest(file)
		if err != nil {
			return err // what it names is not known, so nothing is removed
		}
		for _, e := range m.Entries {
			used[e.Hash] = true
		}
	}
	if len(files) == 0 {
		os.Remove(filepath.Join(s.Dir, "latest.json"))
	}
	objects, _ := filepath.Glob(filepath.Join(s.Dir, "objects", "*", "*"))
	for _, file := range objects {
		if !used[filepath.Base(file)] {
			if err := os.Remove(file); err != nil {
				return err
			}
		}
	}
	return nil
}
