//go:build !linux

package app

// Non-Linux installations opt in with a dedicated state file or directory.
func defaultForecastResumePath(string) string { return "" }
