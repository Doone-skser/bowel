package procinfo

// Environ is the environment the process was started with, nil where it
// can't be read: another user's process, and any on Windows.
func Environ(pid int) []string { return environ(pid) }
