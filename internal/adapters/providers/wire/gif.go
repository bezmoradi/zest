package wire

import (
	"bytes"
	"fmt"
	"image/gif"
	"image/png"
)

func GIFAsPNG(name string, data []byte) ([]byte, error) {
	first, err := gif.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, notSent(name, err)
	}
	var still bytes.Buffer
	if err := png.Encode(&still, first); err != nil {
		return nil, notSent(name, err)
	}
	return still.Bytes(), nil
}

func notSent(name string, err error) error {
	return fmt.Errorf("the GIF image %q can't be sent as PNG, and the API takes no GIF: %w", name, err)
}
