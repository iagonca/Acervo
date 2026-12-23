package install

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestNeedsSelfInstall(t *testing.T) {
	dir := t.TempDir()
	installed := filepath.Join(dir, "Acervo", "Acervo.exe")
	if NeedsSelfInstall(installed, installed) {
		t.Error("o próprio executável instalado não precisa se instalar")
	}
	if NeedsSelfInstall(strings.ToUpper(installed[:1])+installed[1:], installed) {
		t.Error("diferença só de maiúsculas não é outro arquivo")
	}
	if !NeedsSelfInstall(filepath.Join(dir, "Downloads", "Acervo.exe"), installed) {
		t.Error("rodando dos Downloads, precisa se instalar")
	}
}

func TestCopySelf(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "Downloads", "Acervo.exe")
	os.MkdirAll(filepath.Dir(source), 0o755)
	os.WriteFile(source, []byte("binário"), 0o755)
	target := filepath.Join(dir, "AppData", "Acervo", "Acervo.exe")

	if err := CopySelf(source, target); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(target); string(data) != "binário" {
		t.Fatal("cópia com conteúdo errado")
	}
}

func utf16File(text string) []byte {
	units := utf16.Encode([]rune(text))
	data := []byte{0xFF, 0xFE}
	for _, unit := range units {
		data = binary.LittleEndian.AppendUint16(data, unit)
	}
	return data
}

const legacyTask = `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <Actions Context="Author">
    <Exec>
      <Command>C:\Users\Paulo\homilias\.venv\Scripts\pythonw.exe</Command>
      <Arguments>"C:\Users\Paulo\homilias\executar.py"</Arguments>
      <WorkingDirectory>C:\Users\Paulo\Área de Trabalho\homilias</WorkingDirectory>
    </Exec>
  </Actions>
</Task>`

func TestParseTaskXMLReadsUTF16WithWorkingDirectory(t *testing.T) {
	dir, err := ParseTaskXML(utf16File(legacyTask))
	if err != nil {
		t.Fatal(err)
	}
	if dir != `C:\Users\Paulo\Área de Trabalho\homilias` {
		t.Fatalf("pasta = %q", dir)
	}
}

func TestParseTaskXMLFallsBackToScriptPath(t *testing.T) {
	withoutDir := strings.Replace(legacyTask,
		`<WorkingDirectory>C:\Users\Paulo\Área de Trabalho\homilias</WorkingDirectory>`, "", 1)
	dir, err := ParseTaskXML([]byte(withoutDir))
	if err != nil {
		t.Fatal(err)
	}
	if dir != `C:\Users\Paulo\homilias` {
		t.Fatalf("pasta = %q", dir)
	}
}

func TestImportConfigNeverReplacesTheNewOne(t *testing.T) {
	project := t.TempDir()
	os.WriteFile(filepath.Join(project, "config.json"), []byte(`{"pasta_destino": "C:\\x"}`), 0o644)
	legacy := Legacy{ProjectDir: project}

	target := filepath.Join(t.TempDir(), "services", "homilies", "config.json")
	imported, err := ImportConfig(legacy, target)
	if err != nil || !imported {
		t.Fatalf("ImportConfig = %v, %v", imported, err)
	}
	os.WriteFile(target, []byte("novo"), 0o644)
	if imported, _ := ImportConfig(legacy, target); imported {
		t.Fatal("sobrescreveu o config novo")
	}
}
