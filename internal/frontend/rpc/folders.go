package rpc

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/guard"
)

// folder.list is the console's folder chooser in a browser, which cannot open
// one of the system's: without it a person typed a folder's whole path from
// memory. It names folders and no file, so it says less than the shell a task
// has, and the bridge gives it to whoever may add a folder (workspace.save).

type folderListParams struct {
	Path string `json:"path,omitempty"` // absent is the home directory
}
type folderListResult struct {
	Path   string `json:"path"`
	Parent string `json:"parent"` // "" at the top of the disk
	Git    bool   `json:"git"`    // the folder is a git repository's top
	// Refused is why no task may work in the folder itself, "" when one may:
	// the home directory is looked through, never worked in.
	Refused string   `json:"refused"`
	Folders []string `json:"folders"`
	// Omitted counts the folders after the ones listed.
	Omitted int `json:"omitted"`
}

// maxListedFolders bounds a listing: past it a person types the path.
const maxListedFolders = 500

// folderList names the folders in a folder. Those whose name starts with a
// dot are left out, as the system's choosers leave them, and nodwyn's own and
// the credential directories are not looked into. Nothing in a folder listed
// is read, its .git among it: on a Mac that alone asks the person about their
// Desktop, Documents and Downloads as soon as the home directory is shown.
func (s *server) folderList(req request, _ *peer) (any, *rpcError) {
	var p folderListParams
	if err := params(req.Params, &p, "path"); err != nil {
		return nil, err
	}
	if p.Path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, failure(-32000, err.Error())
		}
		p.Path = home
	}
	if err := absolute("path", p.Path); err != nil {
		return nil, err
	}
	path := config.CanonicalPath(p.Path)
	for _, dir := range protectedDirs(s.options.Paths) {
		if path == dir || strings.HasPrefix(path, dir+string(filepath.Separator)) {
			return nil, failure(-32602, "that folder is inside "+dir+", which nodwyn never works in")
		}
	}
	result := folderListResult{Path: path, Folders: []string{}, Refused: RootRefusal(s.options.Paths, path)}
	if parent := filepath.Dir(path); parent != path {
		result.Parent = parent
	}
	var entries []os.DirEntry
	var err error
	// A folder on a network disk may answer slowly.
	s.slow("", func() {
		if entries, err = os.ReadDir(path); err != nil {
			return
		}
		_, gitErr := os.Lstat(filepath.Join(path, ".git"))
		result.Git = gitErr == nil
	})
	if err != nil {
		return nil, failure(-32602, "could not read that folder: "+err.Error())
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		result.Folders = append(result.Folders, e.Name())
	}
	slices.SortFunc(result.Folders, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	if n := len(result.Folders); n > maxListedFolders {
		result.Folders, result.Omitted = result.Folders[:maxListedFolders], n-maxListedFolders
	}
	return result, nil
}

// protectedDirs are nodwyn's own directories and the credential directories
// the guard denies, resolved: no task works in one, or in a folder that holds
// one.
func protectedDirs(paths config.Paths) []string {
	var out []string
	for _, dir := range append([]string{paths.ConfigDir, paths.DataDir}, guard.DefaultDenylist().Dirs...) {
		if dir = evalOr(dir); dir != "" {
			out = append(out, dir)
		}
	}
	return out
}
