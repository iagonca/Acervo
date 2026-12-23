//go:build windows

package install

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows/registry"
)

const (
	runKeyPath   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValueName = "Acervo"
	shortcutName = "Acervo.lnk"
	// AutostartFlag é o argumento com que o Windows abre o app no login: sobe
	// só a bandeja, sem abrir o navegador.
	AutostartFlag = "--autostart"
)

// hidden roda um comando do sistema sem abrir janela de console.
func hidden(ctx context.Context, name string, args ...string) *exec.Cmd {
	command := exec.CommandContext(ctx, name, args...)
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return command
}

// EnableAutostart faz o app abrir junto com o Windows, para este usuário.
// A chave Run do usuário não exige administrador.
func EnableAutostart(executable string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("abrir a chave de inicialização: %w", err)
	}
	defer key.Close()
	return key.SetStringValue(runValueName, fmt.Sprintf(`"%s" %s`, executable, AutostartFlag))
}

// DisableAutostart tira o app da inicialização.
func DisableAutostart() error {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return nil
	}
	defer key.Close()
	if err := key.DeleteValue(runValueName); err != nil && err != registry.ErrNotExist {
		return err
	}
	return nil
}

func shortcutPath() string {
	return filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", shortcutName)
}

// powershellQuote põe um texto entre aspas simples do PowerShell.
func powershellQuote(text string) string {
	return "'" + strings.ReplaceAll(text, "'", "''") + "'"
}

// CreateShortcut cria o atalho "Acervo" no Menu Iniciar. Ele abre a
// interface no navegador, útil quando o ícone da bandeja está escondido.
func CreateShortcut(ctx context.Context, executable string) error {
	script := fmt.Sprintf(
		"$s = (New-Object -ComObject WScript.Shell).CreateShortcut(%s); "+
			"$s.TargetPath = %s; $s.WorkingDirectory = %s; $s.Description = 'Acervo'; $s.Save()",
		powershellQuote(shortcutPath()), powershellQuote(executable),
		powershellQuote(filepath.Dir(executable)))
	output, err := hidden(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput()
	if err != nil {
		return fmt.Errorf("criar o atalho: %w: %s", err, output)
	}
	return nil
}

// RemoveShortcut apaga o atalho do Menu Iniciar.
func RemoveShortcut() error {
	err := os.Remove(shortcutPath())
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// FindLegacy procura a tarefa agendada da instalação antiga.
func FindLegacy(ctx context.Context) (Legacy, error) {
	output, err := hidden(ctx, "schtasks", "/query", "/tn", LegacyTaskName, "/xml").Output()
	if err != nil {
		return Legacy{}, ErrNoLegacyInstall
	}
	dir, err := ParseTaskXML(output)
	if err != nil {
		return Legacy{}, err
	}
	if _, err := os.Stat(dir); err != nil {
		return Legacy{}, fmt.Errorf("a tarefa antiga aponta para %s, que não existe mais", dir)
	}
	return Legacy{ProjectDir: dir}, nil
}

// RemoveLegacyTask apaga a tarefa agendada antiga. Sem isso, a instalação
// antiga continuaria rodando às 07:00 junto com o app, e as duas brigariam
// pela mesma pasta.
func RemoveLegacyTask(ctx context.Context) error {
	output, err := hidden(ctx, "schtasks", "/delete", "/tn", LegacyTaskName, "/f").CombinedOutput()
	if err != nil {
		return fmt.Errorf("remover a tarefa antiga: %w: %s", err, output)
	}
	return nil
}

// ScheduleRemoval apaga a pasta do app depois que o processo atual sair. O
// Windows não deixa apagar o executável em uso, então quem apaga é um cmd
// separado, que espera alguns segundos antes.
func ScheduleRemoval(root string) error {
	command := exec.Command("cmd", "/c", fmt.Sprintf(`ping 127.0.0.1 -n 4 > nul & rmdir /s /q "%s"`, root))
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000 | 0x00000008}
	return command.Start()
}
