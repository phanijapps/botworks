package surface

import (
	"errors"
	"math"
	"regexp"
	"strings"
)

// VisualCatalogID identifies the catalog extension with visual blocks.
const VisualCatalogID = "https://karta.local/ui/catalog/v2"

var attachmentName = regexp.MustCompile(`(?i)^[a-z0-9][a-z0-9_. -]{0,119}\.(png|jpe?g)$`)

// ValidAttachmentName accepts a single local raster attachment filename.
func ValidAttachmentName(name string) bool { return attachmentName.MatchString(name) }

// Chart describes numeric series on a common, ordered axis.
type Chart struct {
	Kind   string   `json:"kind"`
	Unit   string   `json:"unit"`
	Labels []string `json:"labels"`
	Series []Series `json:"series"`
}

// Series pairs a legend label with one value for each chart label.
type Series struct {
	Name   string     `json:"name"`
	Values []*float64 `json:"values"`
}

// Image names the draft's attachment and its accessible presentation.
type Image struct {
	File string `json:"file,omitempty"`
	Alt  string `json:"alt"`
	Pins []Pin  `json:"pins,omitempty"`
}

// Pin identifies a point using fractions from the image's top left.
type Pin struct {
	X     *float64 `json:"x"`
	Y     *float64 `json:"y"`
	Label string   `json:"label"`
}

func validateChart(chart *Chart) error {
	if chart == nil || (chart.Kind != "bar" && chart.Kind != "line") || len(chart.Unit) > 32 ||
		len(chart.Labels) < 1 || len(chart.Labels) > 24 || len(chart.Series) < 1 || len(chart.Series) > 4 {
		return errors.New("chart needs a bar or line type, labels, and one to four numeric series")
	}
	for _, label := range chart.Labels {
		if strings.TrimSpace(label) == "" || len(label) > 80 {
			return errors.New("invalid chart label")
		}
	}
	names := make(map[string]bool)
	for _, series := range chart.Series {
		if strings.TrimSpace(series.Name) == "" || len(series.Name) > 80 || names[series.Name] || len(series.Values) != len(chart.Labels) {
			return errors.New("each chart series needs a unique name and a value for each label")
		}
		names[series.Name] = true
		for _, value := range series.Values {
			if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) || math.Abs(*value) > 1e12 {
				return errors.New("chart value is out of range")
			}
		}
	}
	return nil
}

func validateImage(img *Image) error {
	if img == nil || !ValidAttachmentName(img.File) || strings.TrimSpace(img.Alt) == "" || len(img.Alt) > 240 || len(img.Pins) > 8 {
		return errors.New("image needs an attachment filename and alternative text")
	}
	for _, pin := range img.Pins {
		if !normalized(pin.X) || !normalized(pin.Y) || strings.TrimSpace(pin.Label) == "" || len(pin.Label) > 160 {
			return errors.New("image annotations need labels and coordinates from zero to one")
		}
	}
	return nil
}

func normalized(value *float64) bool {
	return value != nil && *value >= 0 && *value <= 1
}

func validateVisual(b Block) error {
	if len(b.Columns) != 0 || len(b.Rows) != 0 {
		return errors.New("visual blocks use their typed data instead of rows and columns")
	}
	switch b.Component {
	case "Chart":
		return validateChart(b.Chart)
	case "Image":
		return validateImage(b.Image)
	case "Sticker":
		switch b.Sticker {
		case "celebrate", "thanks", "thumbs-up", "heart":
			return nil
		}
	}
	return errors.New("choose a built-in sticker")
}
