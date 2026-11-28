//go:build !windows && !darwin

package main

import (
	"fmt"
	"os"
)

// The job object is the Windows lifetime mechanism. The linux desktop owns its spawned
// instance through its own session handle (desktop_linux.go) and macOS through a process
// group (desktop_darwin.go), so this build's job object is an inert stub - the handle a
// desktop build would hold is platform-owned.
type instanceJob struct{}

func (j *instanceJob) release() {}

func (j *instanceJob) assign(*os.Process) error {
	return fmt.Errorf("the instance job object is Windows-only")
}
