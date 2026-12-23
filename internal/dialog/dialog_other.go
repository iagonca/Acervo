//go:build !windows && !darwin

package dialog

func pickFolder(string, string) (string, error) { return "", ErrUnsupported }
