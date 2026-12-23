//go:build windows

package shell

import (
	"context"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// notifyScript mostra um balão perto do relógio, com o NotifyIcon do .NET. Os
// textos chegam por variáveis de ambiente: assim nada do que está neles é
// interpretado como código do PowerShell.
const notifyScript = `Add-Type -AssemblyName System.Windows.Forms
$balloon = New-Object System.Windows.Forms.NotifyIcon
$balloon.Icon = [System.Drawing.SystemIcons]::Information
$balloon.Visible = $true
$balloon.ShowBalloonTip(8000, $env:ACERVO_TITLE, $env:ACERVO_MESSAGE, [System.Windows.Forms.ToolTipIcon]::Info)
Start-Sleep -Seconds 8
$balloon.Dispose()`

const notifyTimeout = 30 * time.Second

func notify(title, message string) error {
	ctx, cancel := context.WithTimeout(context.Background(), notifyTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", notifyScript)
	command.Env = append(os.Environ(), "ACERVO_TITLE="+title, "ACERVO_MESSAGE="+message)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return command.Run()
}
