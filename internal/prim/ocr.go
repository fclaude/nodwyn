package prim

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"os"

	"github.com/fclaude/nodwyn/internal/extract"
)

// Scans (ADR 70 §4): a PDF whose pages are pictures is read by tesseract,
// where the person has installed it. It is a program nodwyn runs itself, as
// pandoc is, with fixed arguments: a picture nodwyn drew goes in on its
// standard input and text comes out, so it opens no file of the document's
// and nothing the document says becomes an option. It runs in the session's
// work box when there is one, which gives it no network that was not allowed,
// and with the scrubbed environment otherwise; either way the page never
// leaves the computer.

const (
	// ocrPageTime is how long one page may take.
	ocrPageTime = time.Minute
	maxOCRText  = 1 << 20
)

// OCR is what reads the picture of a page, or nil when no tesseract is
// installed.
func OCR(o Options) extract.OCR {
	name := o.Tesseract
	if name == "" {
		name = "tesseract"
	}
	program, err := exec.LookPath(name)
	if err != nil || o.NoBox != nil {
		return nil // no box, no programs
	}
	languages := ""
	return func(ctx context.Context, page []byte) (string, error) {
		if languages == "" {
			listed, err := runOCR(ctx, o, program, nil, "--list-langs")
			if err != nil {
				return "", err
			}
			languages = ocrLanguages(listed, os.Getenv("LC_ALL")+" "+os.Getenv("LC_CTYPE")+" "+os.Getenv("LANG"))
		}
		return runOCR(ctx, o, program, page, "stdin", "stdout", "-l", languages)
	}
}

// ocrNames are tesseract's names for the languages of a locale, for the ones
// that are not its first three letters in English or their own.
var ocrNames = map[string]string{
	"en": "eng", "de": "deu", "fr": "fra", "es": "spa", "pt": "por", "it": "ita", "nl": "nld", "ca": "cat", "gl": "glg",
	"da": "dan", "sv": "swe", "nb": "nor", "no": "nor", "fi": "fin", "pl": "pol", "cs": "ces", "sk": "slk", "sl": "slv",
	"hu": "hun", "ro": "ron", "hr": "hrv", "bg": "bul", "el": "ell", "tr": "tur", "ru": "rus", "uk": "ukr", "he": "heb",
	"ar": "ara", "ja": "jpn", "ko": "kor", "zh": "chi_sim", "vi": "vie", "id": "ind", "hi": "hin", "th": "tha",
}

// ocrLanguages picks what to read a page in: English and the person's own
// language, of those installed, or the first one that is.
func ocrLanguages(listed, locale string) string {
	var installed []string
	for _, line := range strings.Split(listed, "\n")[min(1, strings.Count(listed, "\n")):] {
		if l := strings.TrimSpace(line); l != "" && l != "osd" && l != "equ" && l != "snum" {
			installed = append(installed, l)
		}
	}
	var out []string
	for _, where := range strings.Fields(locale) {
		if l := ocrNames[strings.ToLower(where[:min(2, len(where))])]; l != "" && slices.Contains(installed, l) && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	if slices.Contains(installed, "eng") && !slices.Contains(out, "eng") {
		out = append(out, "eng")
	}
	if len(out) == 0 && len(installed) > 0 {
		out = installed[:1]
	}
	if len(out) == 0 {
		return "eng" // tesseract says what is missing
	}
	return strings.Join(out, "+")
}

func runOCR(parent context.Context, o Options, program string, input []byte, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, ocrPageTime)
	defer cancel()
	cmd, err := command(o, ctx, program, args, childEnv(o))
	if err != nil {
		return "", err
	}
	// Not the workspace: a folder can hold a tessdata of its own.
	if cmd.Dir = o.Scratch; cmd.Dir == "" {
		cmd.Dir = os.TempDir()
	}
	cmd.Stdin = bytes.NewReader(input)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	stdout := &bounded{n: maxOCRText}
	var stderr bytes.Buffer
	err = runStopping(cmd, stdout, &capped{buf: &stderr, n: 4 << 10}, false, o.Box)
	switch {
	case parent.Err() != nil:
		return "", parent.Err()
	case ctx.Err() != nil:
		return "", fmt.Errorf("tesseract took more than %s on one page", ocrPageTime)
	case err != nil:
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", fmt.Errorf("tesseract failed: %s", clip(strings.TrimSpace(stderr.String()), 300))
		}
		return "", err
	case stdout.over:
		return "", errors.New("tesseract wrote more than a page can hold")
	}
	return stdout.buf.String(), nil
}
