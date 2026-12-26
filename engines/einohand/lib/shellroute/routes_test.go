package shellroute

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func TestRegisteredDistribution(t *testing.T) {
	for _, tc := range []struct {
		text string
		want bool
	}{{"", false}, {" \r\n", false}, {"Ubuntu\r\n", true}} {
		if got := registeredDistribution([]byte(tc.text)); got != tc.want {
			t.Errorf("%q: %v", tc.text, got)
		}
		encoded := []byte{0xff, 0xfe}
		for _, unit := range utf16.Encode([]rune(tc.text)) {
			encoded = binary.LittleEndian.AppendUint16(encoded, unit)
		}
		if got := registeredDistribution(encoded); got != tc.want {
			t.Errorf("UTF16 %q: %v", tc.text, got)
		}
	}
}

func TestDetectedRoutesAreStable(t *testing.T) {
	first := Detect()
	names := Names()
	for _, name := range names {
		if !Offered(name) {
			t.Errorf("advertised route %s not offered", name)
		}
	}
	if len(first) > 0 {
		first[0].Name = "mutated"
		if Detect()[0].Name == "mutated" {
			t.Fatal("startup route was mutable")
		}
	}
}
