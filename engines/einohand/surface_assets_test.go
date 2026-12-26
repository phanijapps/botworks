package einohand

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestSurfaceImageNormalizesRaster(t *testing.T) {
	var fixture bytes.Buffer
	if err := png.Encode(&fixture, image.NewRGBA(image.Rect(0, 0, 4, 3))); err != nil {
		t.Fatal(err)
	}
	asset, err := normalizeSurfaceAsset(append(fixture.Bytes(), []byte("trailing marker")...))
	if err != nil || asset.MIME != "image/png" || len(asset.Data) == 0 || bytes.Contains(asset.Data, []byte("trailing marker")) {
		t.Fatalf("valid raster was not normalized: %s %v", asset.MIME, err)
	}
	if _, err := normalizeSurfaceAsset([]byte("<svg/>")); err == nil {
		t.Fatal("accepted a non-raster asset")
	}
}
