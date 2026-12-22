package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/fclaude/nodwyn/internal/extract"
	"github.com/fclaude/nodwyn/internal/guard"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/loop"
	"github.com/fclaude/nodwyn/internal/loopback"
	"github.com/fclaude/nodwyn/internal/redact"
	"github.com/fclaude/nodwyn/internal/window"
)

// Attachment text is capped: the head and the tail of a long document are
// kept, the middle is left out and said so. The whole file stays in the
// workspace for the model to read in ranges.
const (
	maxAttachText  = 48 << 10
	attachTextHead = 36 << 10
)

// Attach adds a file the person chose to the conversation (ADR 22 §3): it
// is copied into the workspace's .nodwyn/attachments, its text extracted by
// type, redacted at ingest and capped, and recorded as an attach record the
// next model request reads as data. An image is attached as an image, after
// its own confirm (attachImage), and so are the pages of a scan, a PDF of
// pictures (attachScan). The session must be idle, and stays so
// until the attachment is done; the file at path is only read.
func (s *Session) Attach(path, name, actor string) (log.Attach, error) {
	ctx, done, err := s.beginAttach()
	if err != nil {
		return log.Attach{}, err
	}
	defer done()
	name = cleanName(name, path)
	if extract.IsImage(path, name) {
		return s.attachImage(ctx, path, name, actor)
	}
	reading, cancel := context.WithTimeout(ctx, time.Minute)
	result, err := extract.File(reading, path, name)
	cancel()
	var scan *extract.ScanError
	if errors.As(err, &scan) {
		return s.attachScan(ctx, path, name, actor, scan)
	}
	if err != nil {
		return log.Attach{}, err
	}
	return s.attachText(path, name, actor, result)
}

// attachText keeps a copy of the file at path and records the text read of
// it, redacted and capped.
func (s *Session) attachText(path, name, actor string, result extract.Result) (log.Attach, error) {
	id, rel, dest, err := s.attachmentPath(name)
	if err != nil {
		return log.Attach{}, fmt.Errorf("attach: keeping a copy: %w", err)
	}
	size, sum, err := copyFile(path, dest)
	if err != nil {
		return log.Attach{}, fmt.Errorf("attach: keeping a copy: %w", err)
	}
	clean := redact.Redact(result.Text, nil)
	var classes []string
	for _, e := range clean.Events {
		classes = append(classes, e.Class)
	}
	text, omitted := clean.Text, 0
	if len(text) > maxAttachText {
		head := cutRunes(text, attachTextHead)
		tail := text[len(text)-(maxAttachText-attachTextHead):]
		for len(tail) > 0 && !utf8Start(tail[0]) {
			tail = tail[1:]
		}
		omitted = len(text) - len(head) - len(tail)
		text = head + "\n[… the middle of the file is not shown …]\n" + tail
	}
	record := log.Attach{ID: id, Name: name, Type: result.Type, Bytes: size, SHA256: sum, Stored: rel, Pages: result.Pages, Text: text, Omitted: omitted, Redactions: classes, Actor: actor}
	if _, err := s.Record(log.KindAttach, record); err != nil {
		return log.Attach{}, err
	}
	record.Text = "" // the caller gets the receipt, not the content again
	return record, nil
}

// imageConfirmWait is how long an image waits for its confirm; unanswered,
// it is not attached.
const imageConfirmWait = 10 * time.Minute

// attachImage attaches an image (ADR 22 §3, amended 2026-10-01). Its pixels
// cannot be redacted, so it is attached only when the person says yes to a
// security confirm that names the file, says so, and names where it will
// go: the control model's host, on this machine or another. --yolo never
// answers that yes and --no-confirm declines it. The image must be one the
// control model takes. It is copied into the attachment store, exactly the
// bytes that were checked, and recorded without them: its type, size,
// digest, dimensions, token estimate and the confirmed host.
func (s *Session) attachImage(ctx context.Context, path, name, actor string) (log.Attach, error) {
	data, img, err := extract.ReadImage(path, name)
	if err != nil {
		return log.Attach{}, err
	}
	vision, err := s.takesImages(ctx)
	if err != nil {
		return log.Attach{}, err
	}
	if !vision {
		return log.Attach{}, s.noVision(name, "an image")
	}
	digest := sha256.Sum256(data)
	tokens := window.ImageTokens(img.Width, img.Height)
	host, approval, err := s.askToSend(ctx, name, name, fmt.Sprintf("%s is an image (%s, %d×%d, %s, about %s tokens).", name, img.Format, img.Width, img.Height, sizeLabel(len(data)), thousands(tokens)))
	if err != nil {
		return log.Attach{}, err
	}
	id, rel, dest, err := s.attachmentPath(name)
	if err != nil {
		return log.Attach{}, fmt.Errorf("attach: keeping a copy: %w", err)
	}
	if err := writeNew(dest, data); err != nil {
		return log.Attach{}, fmt.Errorf("attach: keeping a copy: %w", err)
	}
	record := log.Attach{ID: id, Name: name, Type: "image", Bytes: int64(len(data)), SHA256: hex.EncodeToString(digest[:]), Stored: rel,
		MediaType: img.MediaType, Width: img.Width, Height: img.Height, Tokens: tokens, Destination: host,
		ApprovedBy: approval.Actor, PromptID: approval.PromptID, Actor: actor}
	if _, err := s.Record(log.KindAttach, record); err != nil {
		os.Remove(dest)
		return log.Attach{}, err
	}
	return record, nil
}

// takesImages asks whether the control model does.
func (s *Session) takesImages(ctx context.Context) (bool, error) {
	asking, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	vision, err := s.loop.TakesImages(asking, loop.ControlModel)
	if err != nil {
		return false, fmt.Errorf("attach: could not learn whether the control model takes images: %w", err)
	}
	return vision, nil
}

// askToSend asks the confirm of pixels about to go to the control model, and
// returns the host they may go to. An error is a no, already noted in the
// log. args names what is asked about and what says it in a sentence.
func (s *Session) askToSend(ctx context.Context, name, args, what string) (string, guard.Approval, error) {
	control := s.currentModel()
	host := modelHost(control.URL)
	waiting, cancel := context.WithTimeout(ctx, imageConfirmWait)
	defer cancel()
	approval, err := s.confirmImage(waiting, imagePrompt(args, what, control.Model, host))
	if err != nil || !approval.Allowed {
		why := s.declined(err)
		if _, recErr := s.Record(log.KindNote, log.Note{Text: fmt.Sprintf("image not attached: %s, %s", name, why)}); recErr != nil {
			return "", approval, recErr
		}
		return "", approval, fmt.Errorf("attach: %s is not attached: its confirm was %s", name, why)
	}
	return host, approval, nil
}

// What of a scan is attached: its first pages, each drawn so that a model
// that takes images can read print on it. Ten cost some 11,000 tokens.
const (
	maxScanPages = 10
	scanPageSide = 1600
)

// attachScan attaches a PDF whose pages are pictures (ADR 70 §4). Its pages
// go to the control model as images, after the one confirm an image asks,
// which names how many there are and where they go: nothing else of nodwyn's
// can read them, and nobody can redact them. A model that takes no images
// gets the text tesseract reads of them on this computer, where it is
// installed, as any file's text, and so with nothing to ask.
func (s *Session) attachScan(ctx context.Context, path, name, actor string, scan *extract.ScanError) (log.Attach, error) {
	vision, err := s.takesImages(ctx)
	if err != nil {
		return log.Attach{}, err
	}
	if !vision {
		if ocr := s.ocr(); ocr != nil {
			result, err := extract.FileOCR(ctx, path, name, ocr)
			if err != nil {
				return log.Attach{}, fmt.Errorf("attach: %s: %w", name, err)
			}
			return s.attachText(path, name, actor, result)
		}
		return log.Attach{}, fmt.Errorf("%w; or install tesseract, which reads a scan on this computer", s.noVision(name, "a scan, pictures of pages with no text"))
	}
	data, err := extract.Read(path, name)
	if err != nil {
		return log.Attach{}, err
	}
	pages, total, err := extract.Pages(ctx, data, 0, maxScanPages, scanPageSide)
	if err != nil {
		return log.Attach{}, err
	}
	size, tokens := 0, 0
	for _, p := range pages {
		size, tokens = size+len(p.JPEG), tokens+window.ImageTokens(p.Width, p.Height)
	}
	which := extract.Count(len(pages), "page")
	what := fmt.Sprintf("%s is a scan, with no text to read: its %s would go as images (%s, about %s tokens).", name, which, sizeLabel(size), thousands(tokens))
	if len(pages) < total {
		which = fmt.Sprintf("pages 1 to %d of %d", len(pages), total)
		what = fmt.Sprintf("%s is a scan, with no text to read: its first %d pages of %d would go as images (%s, about %s tokens), and the rest would not.", name, len(pages), total, sizeLabel(size), thousands(tokens))
	}
	host, approval, err := s.askToSend(ctx, name, name+", "+which, what)
	if err != nil {
		return log.Attach{}, err
	}
	id, rel, dest, err := s.attachmentPath(name)
	if err != nil {
		return log.Attach{}, fmt.Errorf("attach: keeping a copy: %w", err)
	}
	if err := writeNew(dest, data); err != nil {
		return log.Attach{}, fmt.Errorf("attach: keeping a copy: %w", err)
	}
	digest := sha256.Sum256(data)
	follow := "Its pages follow as images."
	if len(pages) < total {
		follow = fmt.Sprintf("Its pages 1 to %d follow as images; the others are not shown.", len(pages))
	}
	document := log.Attach{ID: id, Name: name, Type: "pdf", Bytes: int64(len(data)), SHA256: hex.EncodeToString(digest[:]), Stored: rel, Pages: total,
		Text: "[A scan: no page has text. " + follow + "]", Actor: actor}
	records := []log.Attach{document}
	for i, p := range pages {
		file := fmt.Sprintf("page-%d.jpg", i+1)
		if err := writeNew(filepath.Join(filepath.Dir(dest), file), p.JPEG); err != nil {
			return log.Attach{}, fmt.Errorf("attach: keeping a copy: %w", err)
		}
		digest := sha256.Sum256(p.JPEG)
		records = append(records, log.Attach{ID: fmt.Sprintf("%s-%d", id, i+1), Name: fmt.Sprintf("%s, page %d", name, i+1), Type: "image", Bytes: int64(len(p.JPEG)), SHA256: hex.EncodeToString(digest[:]),
			Stored: filepath.ToSlash(filepath.Join(filepath.Dir(rel), file)), MediaType: "image/jpeg", Width: p.Width, Height: p.Height, Tokens: window.ImageTokens(p.Width, p.Height),
			Destination: host, ApprovedBy: approval.Actor, PromptID: approval.PromptID, Actor: actor})
	}
	for _, r := range records {
		if _, err := s.Record(log.KindAttach, r); err != nil {
			return log.Attach{}, err
		}
	}
	document.Text = ""
	return document, nil
}

// confirmImage asks an image's confirm the way the session answers any
// security confirm: a session that answers every confirm with no
// (--no-confirm) declines it, one that answers ordinary confirms itself
// (--yolo, a run's auto_approve) declines it too, as guard.AutoAllow does,
// and otherwise the front-end asks the person.
func (s *Session) confirmImage(ctx context.Context, p guard.Prompt) (guard.Approval, error) {
	switch {
	case s.opts.NoConfirm:
		return guard.Approval{}, nil
	case s.opts.AutoApprove:
		allowed, err := guard.AutoAllow.Confirm(ctx, p)
		return guard.Approval{Allowed: allowed}, err
	case s.opts.Unattended:
		// Nobody to ask.
		return guard.Approval{}, nil
	}
	return s.ConfirmApproval(ctx, p)
}

// declined says why an image's confirm did not allow it.
func (s *Session) declined(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Sprintf("not answered within %d minutes", int(imageConfirmWait.Minutes()))
	case err != nil:
		return "canceled"
	case s.opts.NoConfirm:
		return "declined: this session answers every confirm with no"
	case s.opts.AutoApprove, s.opts.Unattended:
		return "declined: a session that answers confirms itself never answers a security confirm"
	}
	return "declined"
}

// imagePrompt is the confirm of an image or a scan's pages: what it is, that
// its contents cannot be redacted, and where it goes.
func imagePrompt(args, what, model, host string) guard.Prompt {
	where := fmt.Sprintf("It goes to the control model %s at %s, another machine: its pixels leave this computer as they are.", model, host)
	switch {
	case host == "":
		where = fmt.Sprintf("It goes to the control model %s, whose host config.toml does not name.", model)
	case loopback.Host(host):
		where = fmt.Sprintf("It goes to the control model %s at %s, on this machine.", model, host)
	}
	return guard.Prompt{
		Security: true,
		Prim:     "attach image",
		Args:     args,
		Reasons: []string{
			what + " Its contents cannot be redacted: whatever it shows, a password or a key included, reaches the model as it is, and nothing in it is read as text.",
			where,
			"It goes with later requests to that host only, while the conversation shows it; the judge never gets it.",
		},
	}
}

// noVision says why an image, or a scan, cannot be attached to this session,
// and how to change that.
func (s *Session) noVision(name, what string) error {
	c := s.currentModel()
	switch {
	case c.URL == "" || c.Model == "":
		return fmt.Errorf("attach: %s is %s, and no control model is configured to take it; add [control] to %s with a model that takes images", name, what, s.opts.Paths.ConfigFile)
	case c.Provider == "openai" || c.Provider == "anthropic":
		return fmt.Errorf("attach: %s is %s, and the model %s is set as taking no images; if it does, set Takes images to Yes for it in Settings › Models (vision = false in its entry in %s says it does not), or choose a model that does", name, what, c.Model, s.opts.Paths.ConfigFile)
	}
	return fmt.Errorf("attach: %s is %s, and the control model %s does not take images: ollama does not list vision among its capabilities (ollama show %s); choose a vision model for [control] in %s", name, what, c.Model, c.Model, s.opts.Paths.ConfigFile)
}

func sizeLabel(n int) string {
	if n < 1<<20 {
		return fmt.Sprintf("%d KB", (n+1023)>>10)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

// thousands writes n with commas: 1,105.
func thousands(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// attachmentPath makes a new attachment's folder and names its copy: an id,
// its path relative to the workspace root as the log records it, and its
// path on disk. The folders are the repository's own (ownDir): a .nodwyn
// the repository commits as a link would otherwise take the copy where it
// points.
func (s *Session) attachmentPath(name string) (id, rel, dest string, err error) {
	id = strings.ToLower(rand.Text()[:10])
	dir, err := ownDir(s.opts.Repo, 0o700, ".nodwyn", "attachments")
	if err != nil {
		return "", "", "", err
	}
	ignoreAll(dir, "# nodwyn's copies of attached files\n*\n")
	if err := os.Mkdir(filepath.Join(dir, id), 0o700); err != nil {
		return "", "", "", err
	}
	rel = filepath.Join(".nodwyn", "attachments", id, name)
	return id, filepath.ToSlash(rel), filepath.Join(s.opts.Repo, rel), nil
}

// writeNew writes data to a new private file.
func writeNew(dest string, data []byte) error {
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = out.Write(data)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dest)
	}
	return err
}

// beginAttach holds the session for one attachment: no turn starts and no
// other attachment begins until done is called, and Abort or Close cancels
// it, an image's confirm included.
func (s *Session) beginAttach() (context.Context, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch s.busyWith() {
	case holdClosed:
		return nil, nil, errors.New("core: session is closed")
	case holdTurn:
		return nil, nil, errors.New("attach: wait until the current turn ends")
	case holdAttachment:
		return nil, nil, errors.New("attach: another attachment is in progress; wait until it is done")
	case holdSwitch:
		return nil, nil, errors.New("attach: the model is being switched; wait until it is done")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.attaching, s.attachCancel = true, cancel
	s.turns.Add(1)
	return ctx, func() {
		cancel()
		s.mu.Lock()
		s.attaching, s.attachCancel = false, nil
		s.mu.Unlock()
		s.turns.Done()
	}, nil
}

// cleanName keeps a file name a person would recognize, without path
// separators or control characters.
func cleanName(name, path string) string {
	if name == "" {
		name = filepath.Base(path)
	}
	name = filepath.Base(filepath.Clean("/" + name))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '/' || r == '\\' {
			return '_'
		}
		return r
	}, name)
	if name == "" || name == "." || name == "/" || strings.HasPrefix(name, ".") {
		name = "attachment" + strings.TrimLeft(name, ".")
	}
	if len(name) > 120 {
		// The extension is kept when it is one: a "name" made mostly of an
		// extension is cut like any other. The cut falls between runes.
		ext := filepath.Ext(name)
		if len(ext) > 16 {
			ext = ""
		}
		name = cutRunes(name, 120-len(ext)) + ext
	}
	return name
}

func copyFile(src, dest string) (int64, string, error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, "", err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, "", err
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, hash), io.LimitReader(in, extract.MaxInput+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > extract.MaxInput {
		err = errors.New("file grew past the attachment limit while copying")
	}
	if err != nil {
		os.Remove(dest)
		return 0, "", err
	}
	return n, hex.EncodeToString(hash.Sum(nil)), nil
}

func cutRunes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8Start(s[n]) {
		n--
	}
	return s[:n]
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }
