//go:build darwin

package main

import (
	"os"
	"syscall"
)

// darwinOwner holds an agent this launch started. macOS has no job object: the child
// leads its own process group and the app's shutdown path signals it. A hard kill cannot
// run that path; the next launch then connects to the surviving agent.
type darwinOwner struct {
	proc *os.Process
}

func (o *darwinOwner) release() {
	if o == nil || o.proc == nil {
		return
	}
	// serve exits on SIGTERM (cmdServe's NotifyContext); the group is the agent's own.
	_ = syscall.Kill(-o.proc.Pid, syscall.SIGTERM)
	o.proc = nil
}
