package apiconformance

// The distillation health and re-queue scenario (A4): asserted through the
// generated client only, against a fresh home — the tally is empty, every
// dead letter would carry its reason, a re-queue refuses what it must and
// a malformed one is the typed 400.

import (
	"context"
	"fmt"

	c "zbot/daemon/apiclient"
)

func scenarioDistillationStatus(ctx context.Context, d *Driver) error {
	st, err := d.Client.GetDistillationStatusWithResponse(ctx)
	if err != nil || st.JSON200 == nil {
		return fmt.Errorf("status: %+v (%w)", st, err)
	}
	if st.HTTPResponse.Header.Get("Cache-Control") != "no-store" {
		return fmt.Errorf("the status route is never cached: %q", st.HTTPResponse.Header.Get("Cache-Control"))
	}
	// The fixture's seeded memory comes from one distilled session (ok ≥ 1);
	// what a fresh home never has is a dead letter or a last pass before the
	// first tick.
	if s := st.JSON200; s.Dead != 0 || s.Retry != 0 || len(s.DeadSessions) != 0 || s.LastPass != nil {
		return fmt.Errorf("a fresh home has no dead letters and no last pass yet: %+v", s)
	}
	// An unknown session is refused by name, never a failure of the request.
	r, err := d.Client.RetryDistillationWithResponse(ctx, c.RetryDistillationJSONRequestBody{Sessions: &[]string{"no-such-session"}})
	if err != nil || r.JSON200 == nil {
		return fmt.Errorf("retry: %+v (%w)", r, err)
	}
	if res := r.JSON200; res.Requeued != 0 || res.Kicked || len(res.Refused) != 1 || res.Refused[0].Code != "unknown_session" || res.Refused[0].SessionId != "no-such-session" {
		return fmt.Errorf("an unknown session is refused as unknown_session: %+v", res)
	}
	// Neither sessions nor all is the typed 400; both at once is too.
	for _, bad := range []c.RetryDistillationJSONRequestBody{{}, {Sessions: &[]string{"x"}, All: ptr(true)}, {DismissGone: ptr(true), All: ptr(true)}} {
		if r, err := d.Client.RetryDistillationWithResponse(ctx, bad); err != nil || r.JSON400 == nil {
			return fmt.Errorf("%+v → 400: %+v (%w)", bad, r, err)
		}
	}
	// dismiss_gone clears the markers of dead-lettered sessions that no longer exist; the
	// fixture has none, and says so — the worker is not woken for nothing.
	if r, err := d.Client.RetryDistillationWithResponse(ctx, c.RetryDistillationJSONRequestBody{DismissGone: ptr(true)}); err != nil || r.JSON200 == nil || r.JSON200.Dismissed != 0 || r.JSON200.Kicked || r.JSON200.Requeued != 0 {
		return fmt.Errorf("dismiss_gone on nothing gone: %+v (%w)", r, err)
	}
	return nil
}
