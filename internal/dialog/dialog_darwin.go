//go:build darwin

package dialog

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// No Mac (só desenvolvimento), o AppleScript já tem um seletor de pasta.
func pickFolder(title, initial string) (string, error) {
	script := fmt.Sprintf(`POSIX path of (choose folder with prompt %q`, title)
	if info, err := os.Stat(initial); err == nil && info.IsDir() {
		script += fmt.Sprintf(` default location (POSIX file %q)`, initial)
	}
	script += ")"

	output, err := exec.Command("osascript", "-e", script).Output()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		// O osascript sai com erro -128 quando a pessoa cancela.
		return "", ErrCancelled
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(strings.TrimSpace(string(output)), "/"), nil
}
