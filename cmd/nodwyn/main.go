// Command nodwyn is the entrypoint. It parses flags, resolves configuration,
// and hands a core session to a front-end (ADR 10). It contains no
// behaviour of its own: every command is a method on cli, in its own file.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime/debug"

	"github.com/fclaude/nodwyn/internal/config"
	// The terminal emulator the terminal primitives use (ADR 48);
	// the core may not import it itself (ADR 10), so the binary links it in.
	_ "github.com/fclaude/nodwyn/internal/frontend/termvt"
	webui "github.com/fclaude/nodwyn/internal/frontend/web"
)

// version is set by the Makefile via -ldflags; "dev" builds fall back to VCS
// info from the build.
var version = "dev"

func main() {
	args := os.Args[1:]
	// Finder and the Dock start a bundle's executable with no arguments:
	// that is the app.
	if launchedFromBundle(args) {
		if paths, err := defaultPaths(); err == nil {
			prepareBundleLaunch(paths)
		}
		args = []string{"app"}
	}
	if err := newCLI(args).run(); err != nil {
		// A command's own flag set has printed its usage for --help: asking
		// for help is no failure, and "flag: help requested" no message.
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fail(err)
	}
}

// defaultPaths resolves the config and data directories.
func defaultPaths() (config.Paths, error) {
	return config.DefaultPaths()
}

func licenseText() string { return webui.Licenses() }

func versionString() string {
	if version != "dev" {
		return version
	}
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return version
	}
	rev, dirty := "", ""
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			if len(s.Value) >= 12 {
				rev = s.Value[:12]
			}
		case "vcs.modified":
			if s.Value == "true" {
				dirty = "-dirty"
			}
		}
	}
	if rev == "" {
		return version
	}
	return "dev-" + rev + dirty
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "nodwyn:", err)
	os.Exit(1)
}
