package geticon

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
)

var pngSignature = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}

// ExtractPNGFromICO extracts the highest-resolution icon frame from an ICO
// payload as a PNG byte slice. Supports both modern PNG-compressed ICO frames
// and classic 32-bit/24-bit DIB (BMP) ICO frames with zero external dependencies.
func ExtractPNGFromICO(data []byte) ([]byte, int, int, error) {
	if len(data) < 6 {
		return nil, 0, 0, errors.New("geticon: ico payload too short")
	}
	reserved := binary.LittleEndian.Uint16(data[0:2])
	typ := binary.LittleEndian.Uint16(data[2:4])
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if reserved != 0 || typ != 1 || count == 0 {
		return nil, 0, 0, errors.New("geticon: invalid ico header")
	}
	if len(data) < 6+count*16 {
		return nil, 0, 0, errors.New("geticon: truncated ico directory")
	}

	type entry struct {
		w, h   int
		bpp    int
		size   uint32
		offset uint32
	}

	var best *entry
	for i := 0; i < count; i++ {
		off := 6 + i*16
		w := int(data[off])
		if w == 0 {
			w = 256
		}
		h := int(data[off+1])
		if h == 0 {
			h = 256
		}
		bpp := int(binary.LittleEndian.Uint16(data[off+6 : off+8]))
		size := binary.LittleEndian.Uint32(data[off+8 : off+12])
		imgOff := binary.LittleEndian.Uint32(data[off+12 : off+16])
		if uint64(imgOff)+uint64(size) > uint64(len(data)) || size == 0 {
			continue
		}
		cand := &entry{w: w, h: h, bpp: bpp, size: size, offset: imgOff}
		if best == nil || cand.w*cand.h > best.w*best.h || (cand.w*cand.h == best.w*best.h && cand.bpp > best.bpp) {
			best = cand
		}
	}

	if best == nil {
		return nil, 0, 0, errors.New("geticon: no valid ico frames")
	}

	frame := data[best.offset : best.offset+best.size]
	if bytes.HasPrefix(frame, pngSignature) {
		return frame, best.w, best.h, nil
	}

	// Decode classic 32-bit or 24-bit uncompressed DIB BMP inside ICO
	img, err := decodeICODIB(frame, best.w, best.h)
	if err != nil {
		return nil, 0, 0, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), best.w, best.h, nil
}

func decodeICODIB(dib []byte, dirW, dirH int) (image.Image, error) {
	if len(dib) < 40 {
		return nil, errors.New("geticon: truncated ico dib header")
	}
	hdrSize := int(binary.LittleEndian.Uint32(dib[0:4]))
	w := int(int32(binary.LittleEndian.Uint32(dib[4:8])))
	hFull := int(int32(binary.LittleEndian.Uint32(dib[8:12])))
	bpp := int(binary.LittleEndian.Uint16(dib[14:16]))
	compression := binary.LittleEndian.Uint32(dib[16:20])

	if w <= 0 {
		w = dirW
	}
	h := hFull / 2
	if h <= 0 {
		h = dirH
	}
	if compression != 0 || (bpp != 32 && bpp != 24) {
		return nil, errors.New("geticon: unsupported ico dib encoding")
	}

	bytesPerPixel := bpp / 8
	rowStride := ((w*bpp + 31) / 32) * 4
	pixelData := dib[hdrSize:]
	if len(pixelData) < rowStride*h {
		return nil, errors.New("geticon: truncated ico pixel data")
	}

	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		// BMP rows are stored bottom-up
		srcRow := pixelData[(h-1-y)*rowStride:]
		for x := 0; x < w; x++ {
			off := x * bytesPerPixel
			b := srcRow[off]
			g := srcRow[off+1]
			r := srcRow[off+2]
			a := uint8(255)
			if bytesPerPixel == 4 {
				a = srcRow[off+3]
			}
			out.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: a})
		}
	}
	return out, nil
}
