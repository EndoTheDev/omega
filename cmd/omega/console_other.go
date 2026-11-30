//go:build !windows

package main

// attachCallerConsole: the GUI/console split is a Windows PE concern; elsewhere a bare
// launch is always the CLI loop.
func attachCallerConsole() bool { return false }
