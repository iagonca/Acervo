//go:build !windows

package shell

func notify(string, string) error { return nil }
