//go:build !windows

package install

import (
	"context"
	"os"
)

// Fora do Windows não há chave Run, Menu Iniciar nem tarefa antiga: o app
// só roda assim em desenvolvimento, aberto à mão.

// AutostartFlag é o argumento usado pelo Windows ao abrir o app no login.
const AutostartFlag = "--autostart"

func EnableAutostart(string) error                 { return nil }
func DisableAutostart() error                      { return nil }
func CreateShortcut(context.Context, string) error { return nil }
func RemoveShortcut() error                        { return nil }
func FindLegacy(context.Context) (Legacy, error)   { return Legacy{}, ErrNoLegacyInstall }
func RemoveLegacyTask(context.Context) error       { return nil }
func ScheduleRemoval(root string) error            { return os.RemoveAll(root) }
