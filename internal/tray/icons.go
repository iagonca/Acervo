package tray

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"runtime"
)

// Os ícones são desenhados em código, e não guardados como arquivos: são
// círculos de uma cor por estado, e assim a paleta fica num lugar só.

const iconSize = 64

var stateColors = map[State]color.RGBA{
	StateIdle:    {0x1A, 0x7F, 0x4B, 0xFF}, // verde: tudo em dia
	StateBusy:    {0x2F, 0x5F, 0xD0, 0xFF}, // azul: sincronizando ou baixando
	StateWarning: {0xC2, 0x6A, 0x00, 0xFF}, // âmbar: algo pede atenção
	StateError:   {0xB3, 0x26, 0x1E, 0xFF}, // vermelho: falhou
}

// drawIcon desenha um disco da cor do estado com um anel branco por dentro,
// com borda suavizada para não serrilhar no tamanho pequeno da bandeja.
func drawIcon(fill color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, iconSize, iconSize))
	center := float64(iconSize-1) / 2
	outer := float64(iconSize)/2 - 1
	ringOuter, ringInner := outer*0.55, outer*0.35

	for y := 0; y < iconSize; y++ {
		for x := 0; x < iconSize; x++ {
			distance := math.Hypot(float64(x)-center, float64(y)-center)
			alpha := coverage(outer - distance)
			if alpha == 0 {
				continue
			}
			pixel := fill
			// Anel branco: dentro do raio externo do anel e fora do interno.
			ring := math.Min(coverage(ringOuter-distance), coverage(distance-ringInner))
			pixel.R = blend(fill.R, 0xFF, ring)
			pixel.G = blend(fill.G, 0xFF, ring)
			pixel.B = blend(fill.B, 0xFF, ring)
			pixel.A = uint8(alpha * 255)
			img.SetRGBA(x, y, premultiply(pixel))
		}
	}
	return img
}

// coverage transforma a distância até a borda em opacidade (0 a 1), com um
// pixel de transição.
func coverage(edge float64) float64 {
	return math.Max(0, math.Min(1, edge+0.5))
}

func blend(from, to uint8, amount float64) uint8 {
	return uint8(float64(from)*(1-amount) + float64(to)*amount)
}

func premultiply(c color.RGBA) color.RGBA {
	a := float64(c.A) / 255
	return color.RGBA{uint8(float64(c.R) * a), uint8(float64(c.G) * a), uint8(float64(c.B) * a), c.A}
}

func pngBytes(img image.Image) []byte {
	var buffer bytes.Buffer
	_ = png.Encode(&buffer, img)
	return buffer.Bytes()
}

// icoFromPNG embrulha um PNG num arquivo .ico, que é o que a bandeja do
// Windows aceita. Desde o Vista um .ico pode conter um PNG direto.
func icoFromPNG(pngData []byte, size int) []byte {
	var buffer bytes.Buffer
	header := struct{ Reserved, Type, Count uint16 }{0, 1, 1}
	entry := struct {
		Width, Height, Colors, Reserved uint8
		Planes, BitCount                uint16
		Size, Offset                    uint32
	}{uint8(size), uint8(size), 0, 0, 1, 32, uint32(len(pngData)), 6 + 16}
	binary.Write(&buffer, binary.LittleEndian, header)
	binary.Write(&buffer, binary.LittleEndian, entry)
	buffer.Write(pngData)
	return buffer.Bytes()
}

// iconBytes devolve o ícone de um estado no formato que o sistema espera.
func iconBytes(state State) []byte {
	data := pngBytes(drawIcon(stateColors[state]))
	if runtime.GOOS == "windows" {
		return icoFromPNG(data, iconSize)
	}
	return data
}
