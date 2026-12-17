//go:build (!darwin && !linux) || ios

package procinfo

func environ(int) []string { return nil }
