//go:build !windows

package ui

func OpenWindow(string) error       { return nil }
func RunWindowProcess(string) error { return nil }
