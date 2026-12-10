package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/core"
)

// hosts lists the hosts a project's commands may reach from the work box
// without asking (ADR 65), as people allowed them, and takes one off. The
// package registries and config.toml's [box] hosts are every project's,
// and are not listed.
func (c *cli) hosts() error {
	if err := c.rejectGlobals("hosts: put --%s after hosts"); err != nil {
		return err
	}
	fs := flag.NewFlagSet("hosts", flag.ContinueOnError)
	repo := fs.String("repo", ".", "project folder")
	remove := fs.String("remove", "", "a host to take off the project's list")
	if err := fs.Parse(c.rest()); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("hosts: use --repo PATH, and --remove HOST to take one off")
	}
	root := config.CanonicalPath(*repo)
	if info, err := os.Stat(root); err != nil || !info.IsDir() {
		return fmt.Errorf("hosts: %s is not a folder", root)
	}
	if *remove != "" {
		if err := core.RemoveProjectHost(c.paths, root, *remove); err != nil {
			return err
		}
		fmt.Printf("%s is off the project's hosts. A task open now keeps it until it ends.\n", *remove)
		return nil
	}
	list, err := core.ProjectHosts(c.paths, root)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Println("No host was allowed for this project: its commands reach the package registries and config.toml's [box] hosts.")
		return nil
	}
	for _, h := range list {
		fmt.Println(h)
	}
	return nil
}
