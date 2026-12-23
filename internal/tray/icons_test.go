package tray

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"testing"
)

func TestEveryStateHasADistinctIcon(t *testing.T) {
	seen := map[string]State{}
	for _, state := range []State{StateIdle, StateBusy, StateWarning, StateError} {
		data := pngBytes(drawIcon(stateColors[state]))
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("estado %d: PNG inválido: %v", state, err)
		}
		if img.Bounds().Dx() != iconSize {
			t.Fatalf("estado %d: tamanho %d", state, img.Bounds().Dx())
		}
		if other, exists := seen[string(data)]; exists {
			t.Fatalf("estados %d e %d têm o mesmo ícone", state, other)
		}
		seen[string(data)] = state
	}
}

func TestIconHasTransparentCornersAndOpaqueCenterRing(t *testing.T) {
	img := drawIcon(stateColors[StateIdle])
	if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
		t.Fatal("o canto deveria ser transparente")
	}
	// A 45% do raio fica o anel branco.
	radius := float64(iconSize / 2)
	x := iconSize/2 + int(radius*0.45)
	r, g, b, a := img.At(x, iconSize/2).RGBA()
	if a != 0xFFFF || r < 0xF000 || g < 0xF000 || b < 0xF000 {
		t.Fatalf("esperava branco opaco no anel, veio %x %x %x %x", r, g, b, a)
	}
}

func TestIcoWrapsThePNG(t *testing.T) {
	data := pngBytes(drawIcon(stateColors[StateBusy]))
	ico := icoFromPNG(data, iconSize)

	if binary.LittleEndian.Uint16(ico[2:]) != 1 || binary.LittleEndian.Uint16(ico[4:]) != 1 {
		t.Fatal("cabeçalho de .ico inválido")
	}
	if size := binary.LittleEndian.Uint32(ico[14:]); int(size) != len(data) {
		t.Fatalf("tamanho declarado %d, PNG tem %d", size, len(data))
	}
	if offset := binary.LittleEndian.Uint32(ico[18:]); !bytes.Equal(ico[offset:], data) {
		t.Fatal("o PNG não está no deslocamento declarado")
	}
}
