package branding

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
)

func PNG(size int) []byte {
	canvas := image.NewNRGBA(image.Rect(0, 0, size, size))
	for vertical := 0; vertical < size; vertical++ {
		for horizontal := 0; horizontal < size; horizontal++ {
			scaledX := horizontal * 64 / size
			scaledY := vertical * 64 / size
			inside := scaledX >= 21 && scaledX <= 29 && scaledY >= 10 && scaledY <= 53 || scaledX >= 36 && scaledX <= 44 && scaledY >= 22 && scaledY <= 53 || scaledX >= 8 && scaledX <= 16 && scaledY >= 29 && scaledY <= 53
			if inside {
				canvas.Set(horizontal, vertical, color.NRGBA{R: 43, G: 163, B: 129, A: 255})
			}
		}
	}
	var buffer bytes.Buffer
	_ = png.Encode(&buffer, canvas)
	return buffer.Bytes()
}
func ICO() []byte {
	sizes := []int{16, 32, 48, 64, 128, 256}
	header := make([]byte, 6+16*len(sizes))
	binary.LittleEndian.PutUint16(header[2:], 1)
	binary.LittleEndian.PutUint16(header[4:], uint16(len(sizes)))
	result := header
	for index, size := range sizes {
		data := PNG(size)
		entry := header[6+16*index:]
		entry[0], entry[1] = byte(size%256), byte(size%256)
		binary.LittleEndian.PutUint16(entry[4:], 1)
		binary.LittleEndian.PutUint16(entry[6:], 32)
		binary.LittleEndian.PutUint32(entry[8:], uint32(len(data)))
		binary.LittleEndian.PutUint32(entry[12:], uint32(len(result)))
		result = append(result, data...)
	}
	copy(result, header)
	return result
}
func ICNS() []byte {
	var contents bytes.Buffer
	for _, item := range []struct {
		name string
		size int
	}{{"ic07", 128}, {"ic08", 256}, {"ic09", 512}} {
		data := PNG(item.size)
		contents.WriteString(item.name)
		_ = binary.Write(&contents, binary.BigEndian, uint32(len(data)+8))
		contents.Write(data)
	}
	var result bytes.Buffer
	result.WriteString("icns")
	_ = binary.Write(&result, binary.BigEndian, uint32(contents.Len()+8))
	result.Write(contents.Bytes())
	return result.Bytes()
}
