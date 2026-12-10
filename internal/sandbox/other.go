//go:build !darwin && !linux

package sandbox

import (
	"fmt"
	"os/exec"
)

func openPlatform(*Box) (platform, string, error) {
	return nil, "", fmt.Errorf("%w: the work box runs on macOS and Linux (Windows through WSL 2)", ErrUnavailable)
}

// WrapBrowser refuses: the browser runs where the work box does.
func WrapBrowser(...string) func(*exec.Cmd) error {
	return func(*exec.Cmd) error {
		return fmt.Errorf("%w: the work box runs on macOS and Linux", ErrUnavailable)
	}
}
