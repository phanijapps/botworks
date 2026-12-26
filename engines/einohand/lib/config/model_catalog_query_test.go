package config

import (
	"strings"
	"testing"
)

// The load error names scheme, host and path — never the query, where
// an operator may have put a token.
func TestModelCatalogLoadErrorNeverCarriesTheQuery(t *testing.T) {
	_, err := loadWith(t, "model_catalog:\n    url: 'http://catalog.example/api.json?token=SECRET-TOKEN'\n")
	if err == nil || !strings.Contains(err.Error(), "model_catalog.url") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("the load error carries the query: %v", err)
	}
	if !strings.Contains(err.Error(), "http://catalog.example/api.json") {
		t.Fatalf("the load error lost the address: %v", err)
	}
}
