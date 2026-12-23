package homilies

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// folderItem é uma homilia na pasta de destino.
type folderItem struct {
	Number   Number
	Title    string
	FileName string
	// Size é -1 quando o sistema não informa o tamanho.
	Size int64
}

// folder são as homilias da pasta, em ordem de número.
type folder []folderItem

// scanFolder lê a pasta de destino. Pasta inexistente devolve acervo vazio.
//
// Só o nome e o tamanho são lidos, nunca o conteúdo: com os Arquivos Sob
// Demanda do OneDrive, abrir um vídeo antigo forçaria o download dele.
func scanFolder(directory string) (folder, error) {
	entries, err := os.ReadDir(directory)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var items folder
	for _, entry := range entries {
		extension := filepath.Ext(entry.Name())
		if entry.IsDir() || !strings.EqualFold(extension, ".mp4") {
			continue
		}
		number, title, ok := parseFileName(strings.TrimSuffix(entry.Name(), extension))
		if !ok {
			continue
		}
		item := folderItem{Number: number, Title: title, FileName: entry.Name(), Size: -1}
		if info, err := entry.Info(); err == nil {
			item.Size = info.Size()
		}
		items = append(items, item)
	}
	slices.SortStableFunc(items, func(a, b folderItem) int { return a.Number.Compare(b.Number) })
	return items, nil
}

func (f folder) highest() *folderItem {
	if len(f) == 0 {
		return nil
	}
	return &f[len(f)-1]
}

// nextNumber é derivado do que está na pasta, e por isso não dessincroniza.
func (f folder) nextNumber() Number {
	if highest := f.highest(); highest != nil {
		return highest.Number.next()
	}
	return Number{Value: 1}
}
