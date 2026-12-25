package domain

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
)

const (
	maxScalePixels = 50_000_000
	scaledQuality  = 85
	shrinkStep     = 0.75
	maxShrinks     = 12
)

type Prepared struct {
	Image      Image
	Width      int
	Height     int
	Scaled     bool
	FromWidth  int
	FromHeight int
	FromBytes  int
}

func (p Prepared) Describe() string {
	text := fmt.Sprintf("%s (%s, %s)", p.Image.Name, p.Image.MediaType, FormatSize(len(p.Image.Data)))
	switch {
	case !p.Scaled:
		return text
	case p.Width != p.FromWidth || p.Height != p.FromHeight:
		return fmt.Sprintf("%s, scaled down from %dx%d to %dx%d pixels to fit the API's limits", text, p.FromWidth, p.FromHeight, p.Width, p.Height)
	}
	return fmt.Sprintf("%s, encoded again from %s to fit the API's limits", text, FormatSize(p.FromBytes))
}

func SniffImage(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return MediaPNG
	case bytes.HasPrefix(data, []byte{0xff, 0xd8, 0xff}):
		return MediaJPEG
	case bytes.HasPrefix(data, []byte("GIF87a")), bytes.HasPrefix(data, []byte("GIF89a")):
		return MediaGIF
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return MediaWebP
	}
	return ""
}

func PrepareImage(name string, data []byte, limits ImageLimits) (Prepared, error) {
	mediaType := SniffImage(data)
	if mediaType == "" {
		return Prepared{}, ErrNotImage
	}
	width, height, err := imageSize(mediaType, data)
	if err != nil {
		return Prepared{}, fmt.Errorf("looks like a %s image but its header can't be read: %w", kindName(mediaType), err)
	}
	orientation := 1
	if mediaType == MediaJPEG {
		orientation = exifOrientation(data)
	}
	shownWidth, shownHeight := width, height
	if orientation >= 5 {
		shownWidth, shownHeight = height, width
	}
	p := Prepared{
		Image:      Image{Name: name, MediaType: mediaType, Data: data},
		Width:      shownWidth,
		Height:     shownHeight,
		FromWidth:  shownWidth,
		FromHeight: shownHeight,
		FromBytes:  len(data),
	}
	if len(data) <= limits.MaxBytes && max(width, height) <= limits.MaxEdge {
		return p, nil
	}
	if mediaType == MediaWebP {
		return Prepared{}, webpTooBig(width, height, len(data), limits)
	}
	if width*height > maxScalePixels {
		return Prepared{}, fmt.Errorf("is a %s image of %dx%d pixels, more than the %d megapixels Zest scales down", kindName(mediaType), width, height, maxScalePixels/1_000_000)
	}
	src, err := decodeImage(mediaType, data)
	if err != nil {
		return Prepared{}, fmt.Errorf("looks like a %s image but can't be read: %w", kindName(mediaType), err)
	}
	oriented := orient(toRGBA(src), orientation)
	outType := MediaPNG
	if mediaType == MediaJPEG {
		outType = MediaJPEG
	}
	scale := min(1, float64(limits.MaxEdge)/float64(max(shownWidth, shownHeight)))
	for range maxShrinks {
		w := max(1, int(math.Round(float64(shownWidth)*scale)))
		h := max(1, int(math.Round(float64(shownHeight)*scale)))
		out, err := encodeImage(outType, resize(oriented, w, h))
		if err != nil {
			return Prepared{}, fmt.Errorf("couldn't be scaled down: %w", err)
		}
		if len(out) <= limits.MaxBytes {
			p.Image.MediaType, p.Image.Data = outType, out
			p.Width, p.Height, p.Scaled = w, h, true
			return p, nil
		}
		scale *= shrinkStep
	}
	return Prepared{}, fmt.Errorf("is a %s image of %s that Zest couldn't scale down below the API's %s per image", kindName(mediaType), FormatSize(len(data)), FormatSize(limits.MaxBytes))
}

func kindName(mediaType string) string {
	switch mediaType {
	case MediaPNG:
		return "PNG"
	case MediaJPEG:
		return "JPEG"
	case MediaGIF:
		return "GIF"
	}
	return "WebP"
}

func webpTooBig(width, height, size int, limits ImageLimits) error {
	var why string
	if max(width, height) > limits.MaxEdge {
		why = fmt.Sprintf("is a WebP image of %dx%d pixels, more than the %d pixels a side Zest sends", width, height, limits.MaxEdge)
	} else {
		why = fmt.Sprintf("is a WebP image of %s, more than the %s per image the API takes", FormatSize(size), FormatSize(limits.MaxBytes))
	}
	return fmt.Errorf("%s, and Zest can't scale a WebP image down: convert it to PNG or JPEG first", why)
}

func (i Image) Size() (int, int, error) {
	return imageSize(i.MediaType, i.Data)
}

func imageSize(mediaType string, data []byte) (int, int, error) {
	var cfg image.Config
	var err error
	switch mediaType {
	case MediaPNG:
		cfg, err = png.DecodeConfig(bytes.NewReader(data))
	case MediaJPEG:
		cfg, err = jpeg.DecodeConfig(bytes.NewReader(data))
	case MediaGIF:
		cfg, err = gif.DecodeConfig(bytes.NewReader(data))
	default:
		return webpSize(data)
	}
	if err != nil {
		return 0, 0, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, errors.New("it has no pixels")
	}
	return cfg.Width, cfg.Height, nil
}

func webpSize(d []byte) (int, int, error) {
	if len(d) < 30 {
		return 0, 0, errors.New("the WebP header is cut short")
	}
	switch string(d[12:16]) {
	case "VP8 ":
		if d[23] != 0x9d || d[24] != 0x01 || d[25] != 0x2a {
			return 0, 0, errors.New("the VP8 frame has no start code")
		}
		return int(binary.LittleEndian.Uint16(d[26:]) & 0x3fff), int(binary.LittleEndian.Uint16(d[28:]) & 0x3fff), nil
	case "VP8L":
		if d[20] != 0x2f {
			return 0, 0, errors.New("the VP8L chunk has no signature")
		}
		bits := binary.LittleEndian.Uint32(d[21:])
		return int(bits&0x3fff) + 1, int(bits>>14&0x3fff) + 1, nil
	case "VP8X":
		return 1 + int(d[24]) | int(d[25])<<8 | int(d[26])<<16, 1 + int(d[27]) | int(d[28])<<8 | int(d[29])<<16, nil
	}
	return 0, 0, fmt.Errorf("unknown WebP chunk %q", d[12:16])
}

func decodeImage(mediaType string, data []byte) (image.Image, error) {
	r := bytes.NewReader(data)
	switch mediaType {
	case MediaPNG:
		return png.Decode(r)
	case MediaJPEG:
		return jpeg.Decode(r)
	}
	return gif.Decode(r)
}

func encodeImage(mediaType string, img image.Image) ([]byte, error) {
	var b bytes.Buffer
	var err error
	if mediaType == MediaJPEG {
		err = jpeg.Encode(&b, img, &jpeg.Options{Quality: scaledQuality})
	} else {
		err = png.Encode(&b, img)
	}
	return b.Bytes(), err
}

func toRGBA(src image.Image) *image.RGBA {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

func orient(src *image.RGBA, orientation int) *image.RGBA {
	if orientation < 2 || orientation > 8 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := w, h
	if orientation >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		for x := range dw {
			sx, sy := sourcePixel(orientation, x, y, w, h)
			copy(dst.Pix[dst.PixOffset(x, y):dst.PixOffset(x, y)+4], src.Pix[src.PixOffset(sx, sy):src.PixOffset(sx, sy)+4])
		}
	}
	return dst
}

func sourcePixel(orientation, x, y, w, h int) (int, int) {
	switch orientation {
	case 2:
		return w - 1 - x, y
	case 3:
		return w - 1 - x, h - 1 - y
	case 4:
		return x, h - 1 - y
	case 5:
		return y, x
	case 6:
		return y, h - 1 - x
	case 7:
		return w - 1 - y, h - 1 - x
	}
	return w - 1 - y, x
}

func resize(src *image.RGBA, w, h int) *image.RGBA {
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	if sw == w && sh == h {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		y0 := y * sh / h
		y1 := max((y+1)*sh/h, y0+1)
		for x := range w {
			x0 := x * sw / w
			x1 := max((x+1)*sw/w, x0+1)
			var sum [4]int
			for sy := y0; sy < y1; sy++ {
				row := src.Pix[src.PixOffset(x0, sy):src.PixOffset(x1, sy)]
				for i := 0; i < len(row); i += 4 {
					sum[0] += int(row[i])
					sum[1] += int(row[i+1])
					sum[2] += int(row[i+2])
					sum[3] += int(row[i+3])
				}
			}
			n := (x1 - x0) * (y1 - y0)
			o := dst.PixOffset(x, y)
			for c := range 4 {
				dst.Pix[o+c] = uint8((sum[c] + n/2) / n)
			}
		}
	}
	return dst
}

func exifOrientation(data []byte) int {
	for i := 2; i+4 <= len(data); {
		if data[i] != 0xff {
			return 1
		}
		marker := data[i+1]
		switch {
		case marker == 0xff:
			i++
			continue
		case marker == 0xd8 || marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7):
			i += 2
			continue
		case marker == 0xda || marker == 0xd9:
			return 1
		}
		size := int(data[i+2])<<8 | int(data[i+3])
		if size < 2 || i+2+size > len(data) {
			return 1
		}
		segment := data[i+4 : i+2+size]
		if marker == 0xe1 && bytes.HasPrefix(segment, []byte("Exif\x00\x00")) {
			return tiffOrientation(segment[6:])
		}
		i += 2 + size
	}
	return 1
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	if order.Uint16(t[2:]) != 42 {
		return 1
	}
	off := int(order.Uint32(t[4:]))
	if off < 8 || off+2 > len(t) {
		return 1
	}
	for k := range int(order.Uint16(t[off:])) {
		e := off + 2 + 12*k
		if e+12 > len(t) {
			return 1
		}
		if order.Uint16(t[e:]) == 0x0112 && order.Uint16(t[e+2:]) == 3 {
			if v := int(order.Uint16(t[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}
