//go:build !windows

package engine

import "os/exec"

// hideChildConsole is a no-op off Windows: only Windows allocates
// a console window for console-subsystem children of a GUI process.
// On Linux/macOS there is no console window to suppress, and the
// child's output pipes work exactly as before.
func hideChildConsole(cmd *exec.Cmd) {}
