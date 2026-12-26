// The model catalog's scenarios: the listing and the one explicit
// outbound operation. Split from scenarios.go for the 500-LOC budget.

package apiconformance

import (
	"context"
	"fmt"
	"net/http"
)

// scenarioCatalogRefreshDisabled: the fixture disables the catalog URL
// (model_catalog.url: ""), so the one outbound operation does not exist —
// 404 not_found — and nothing is fetched. The bundled snapshot still
// answers through the listing.
func scenarioCatalogRefreshDisabled(ctx context.Context, d *Driver) error {
	r, err := d.Client.RefreshModelCatalogWithResponse(ctx, jsonContentType) // a bodyless mutation: the guard wants the JSON content type
	if err != nil {
		return fmt.Errorf("%w", err)
	}
	if r.HTTPResponse.StatusCode != http.StatusNotFound {
		return fmt.Errorf("status %s, want 404 when no catalog URL is configured", status(r.HTTPResponse))
	}
	if r.JSON404 == nil || r.JSON404.Code != "not_found" {
		return fmt.Errorf("404 body = %+v, want code not_found", r.JSON404)
	}
	return nil
}
