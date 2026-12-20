//go:build !unix

package main

import "os/exec"

// ownGroup and endGroup have no process groups to use here: the harness
// runs bash and Docker, which it is used with on Unix alone.
func ownGroup(*exec.Cmd) {}

func endGroup(*exec.Cmd) {}
