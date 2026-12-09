package branding

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"testing"
)

func TestICOContainsDesktopResolutions(testingContext *testing.T) {
	data := ICO()
	sizes := []int{16, 32, 48, 64, 128, 256}
	if binary.LittleEndian.Uint16(data[:2]) != 0 || binary.LittleEndian.Uint16(data[2:4]) != 1 || int(binary.LittleEndian.Uint16(data[4:6])) != len(sizes) {
		testingContext.Fatal("invalid ICO header")
	}
	offset := 6 + len(sizes)*16
	for index, size := range sizes {
		entry := data[6+index*16 : 6+(index+1)*16]
		length := int(binary.LittleEndian.Uint32(entry[8:12]))
		position := int(binary.LittleEndian.Uint32(entry[12:16]))
		if int(entry[0]) != size%256 || int(entry[1]) != size%256 || position != offset || position+length > len(data) {
			testingContext.Fatalf("invalid %dpx ICO entry", size)
		}
		frame := data[position : position+length]
		configuration, err := png.DecodeConfig(bytes.NewReader(frame))
		if err != nil || configuration.Width != size || configuration.Height != size || !bytes.Equal(frame, PNG(size)) {
			testingContext.Fatalf("%dpx ICO frame does not match the runtime icon: %v", size, err)
		}
		offset += length
	}
	if offset != len(data) {
		testingContext.Fatal("unexpected ICO payload")
	}
}
