package core

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fclaude/brote/scheme"
)

// codeExtensions and codeFiles are what makes a folder one with code in it:
// source files, and the files a build or a package manager reads. Web pages
// and data files are left out, since documents are exported as them.
var (
	codeExtensions = []string{".go", ".py", ".ipynb", ".js", ".jsx", ".mjs", ".ts", ".tsx", ".rs", ".java", ".kt", ".swift", ".rb",
		".php", ".c", ".cc", ".cpp", ".h", ".hpp", ".cs", ".scm", ".sh", ".sql", ".lua", ".pl", ".r", ".jl", ".hs", ".ex", ".exs",
		".erl", ".clj", ".scala", ".dart", ".m", ".vue", ".svelte", ".css", ".tf", ".nix", ".zig"}
	codeFiles = []string{"Makefile", "Dockerfile", "Containerfile", "CMakeLists.txt", "package.json", "Cargo.toml", "pyproject.toml",
		"Gemfile", "AGENTS.md", "CLAUDE.md"}
)

// maxCodeLook is how many entries codeFolder reads before it gives up.
const maxCodeLook = 5000

// codeFolder reports whether root holds code: a git work tree does, whatever
// is in it, and so does a folder with a source or build file in it or in two
// levels of folders below. It looks at names only, the nearest first, and
// passes over hidden folders and installed packages.
func codeFolder(root string) bool {
	if _, err := os.Stat(filepath.Join(root, ".git")); err == nil {
		return true
	}
	level, looked := []string{root}, 0
	for depth := 0; depth < 3; depth++ {
		var below []string
		for _, dir := range level {
			entries, _ := os.ReadDir(dir)
			for _, e := range entries {
				if looked++; looked > maxCodeLook {
					return false
				}
				name := e.Name()
				switch {
				case e.IsDir():
					if !strings.HasPrefix(name, ".") && name != "node_modules" {
						below = append(below, filepath.Join(dir, name))
					}
				case slices.Contains(codeFiles, name), slices.Contains(codeExtensions, strings.ToLower(filepath.Ext(name))):
					return true
				}
			}
		}
		level = below
	}
	return false
}

// registerCodeFolder adds (folder-changed?), and (code-folder?), by which the default prompts leave
// the rules on changing code out of a folder that has none.
func (s *Session) registerCodeFolder() error {
	has := codeFolder(s.opts.Repo)
	if err := s.interp.Register(&scheme.Prim{
		Name: "folder-changed?",
		Meta: scheme.Meta{
			Doc:    "True when the session's folder, one that is no git work tree, differs from how this turn found it, whatever changed it: a file tool, a command or the person. False in a git work tree, where git-status says so, and when the folder was not kept before the turn.",
			Hidden: true,
			Origin: "builtin",
		},
		Handler: func(c *scheme.Call) (scheme.Value, error) { return scheme.Bool(s.folderChanged(c.Ctx)), nil },
	}); err != nil {
		return err
	}
	return s.interp.Register(&scheme.Prim{
		Name: "code-folder?",
		Meta: scheme.Meta{
			Doc:    "True when the session's folder holds code: a git work tree, or a folder with a source or build file at most two folders down. Read once, as the session starts. The default prompts give code-rules only then.",
			Hidden: true,
			Origin: "builtin",
		},
		Handler: func(*scheme.Call) (scheme.Value, error) { return scheme.Bool(has), nil },
	})
}
