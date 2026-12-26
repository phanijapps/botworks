package einohand

import (
	"bytes"
	"errors"
	"image"
	"image/jpeg"
	"image/png"

	"zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/lib/surface"
)

const (
	imageMaxBytes = 8 << 20
	cardMaxBytes  = 16 << 20
	imageMaxSide  = 4096
)

func prepareSurfaceAssets(card *surface.Snapshot, read func(string) ([]byte, error)) ([]store.SurfaceAsset, error) {
	var assets []store.SurfaceAsset
	total := 0
	for i := range card.Message.Create.Components {
		block := &card.Message.Create.Components[i]
		if block.Image == nil {
			continue
		}
		if len(assets) >= 4 {
			return nil, errors.New("use up to four images")
		}
		raw, err := read(block.Image.File)
		if err != nil {
			return nil, err
		}
		asset, err := normalizeSurfaceAsset(raw)
		if err != nil {
			return nil, err
		}
		total += len(asset.Data)
		if total > cardMaxBytes {
			return nil, errors.New("saved images exceed 16 MiB in total")
		}
		block.Image.File = ""
		asset.BlockID = block.ID
		assets = append(assets, asset)
	}
	return assets, nil
}

func normalizeSurfaceAsset(raw []byte) (store.SurfaceAsset, error) {
	config, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "png" && format != "jpeg") ||
		config.Width < 1 || config.Height < 1 || config.Width > imageMaxSide || config.Height > imageMaxSide {
		return store.SurfaceAsset{}, errors.New("use a valid PNG or JPEG up to 4096 pixels per side")
	}
	decoded, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return store.SurfaceAsset{}, errors.New("could not decode the image")
	}
	var normalized bytes.Buffer
	if format == "png" {
		err = png.Encode(&normalized, decoded)
	} else {
		err = jpeg.Encode(&normalized, decoded, &jpeg.Options{Quality: 90})
	}
	if err != nil || normalized.Len() > imageMaxBytes {
		return store.SurfaceAsset{}, errors.New("normalized image exceeds 8 MiB")
	}
	return store.SurfaceAsset{MIME: "image/" + format, Data: normalized.Bytes()}, nil
}
