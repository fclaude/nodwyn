package sandbox

import (
	"os"
	"runtime"
)

// browserEnv is the environment of the task's browser: enough for Chromium
// to run, and none of the daemon's own (a key in it would be the page's).
func browserEnv(home string) []string {
	env := []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=" + home, "LANG=en_US.UTF-8"}
	if runtime.GOOS == "darwin" {
		env = append(env, "TMPDIR="+os.TempDir())
	}
	return env
}
