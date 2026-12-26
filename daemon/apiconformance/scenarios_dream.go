package apiconformance

// The dream cycle's operator surface (knowledge-graph F) over the fixture —
// asserted through the generated client only. The fixture's realm is `user`
// with three entities and two edges; a dream rehearses its focal points and
// is idempotent on a second call. Rule 4 is proven end to end here: the two
// VIRTUAL topics (`dream:<realm>`, `operator`) have no session row, and a
// client subscribed before the work receives its event.

import (
	"context"
	"fmt"
	"os"
	"strings"

	c "zbot/daemon/apiclient"
	"zbot/daemon/apiclient/sse"
	"zbot/zh/domain"
)

// awaitTool reads the stream until one alaya_tool_invoked frame names the
// tool — the proof that the topic is reachable and the event arrives.
func awaitTool(frames <-chan sse.Frame, errs <-chan error, tool string) error {
	for i := 0; i < 200; i++ {
		select {
		case f, open := <-frames:
			if !open {
				return fmt.Errorf("the stream closed before %s arrived", tool)
			}
			if strings.Contains(f.Data, `"tool":"`+tool+`"`) {
				return nil
			}
		case err := <-errs:
			return fmt.Errorf("the events stream: %w", err)
		}
	}
	return fmt.Errorf("no %s frame arrived", tool)
}

func scenarioDream(ctx context.Context, d *Driver) error {
	// The realm's topic streams without a session row, and the event arrives.
	frames, errs, stop, err := d.Stream(ctx, domain.DreamTopicPrefix+"user")
	if err != nil {
		return fmt.Errorf("the dream topic must stream without a session row: %w", err)
	}
	defer stop()
	r, err := d.Client.DreamNowWithResponse(ctx, c.DreamNowJSONRequestBody{})
	if err != nil || r.JSON200 == nil {
		return fmt.Errorf("dream: %+v (%w)", r, err)
	}
	first := r.JSON200
	if first.Realm != "user" || first.Briefings == 0 || first.FocalPoints == 0 || first.Records == 0 || first.Consolidated != 0 {
		return fmt.Errorf("the first dream rehearses and writes briefings (nothing to fold yet): %+v", first)
	}
	if err := awaitTool(frames, errs, "dream"); err != nil {
		return err
	}
	// Idempotent: the realm did not change — nothing written.
	r, err = d.Client.DreamNowWithResponse(ctx, c.DreamNowJSONRequestBody{})
	if err != nil || r.JSON200 == nil || r.JSON200.Briefings != 0 {
		return fmt.Errorf("a second dream on an unchanged realm writes nothing: %+v (%w)", r.JSON200, err)
	}
	// The dream's briefings are records the operator can read (source dream).
	h, err := d.Client.SearchMemoryRecordsWithResponse(ctx, &c.SearchMemoryRecordsParams{Q: "Acme"})
	if err != nil || h.JSON200 == nil {
		return fmt.Errorf("records: %+v (%w)", h, err)
	}
	// The operator's actions are emitted on the virtual `operator` topic: a client
	// subscribed before a forget receives it. The record is the dream's OWN briefing —
	// the fixture's seeded records are untouched (this is the last scenario).
	var briefing *c.RecallHit
	for i := range h.JSON200.Items {
		if it := &h.JSON200.Items[i]; it.Record.Provenance.Source == c.MemoryProvenanceSourceDream {
			briefing = it
			break
		}
	}
	if briefing == nil {
		return fmt.Errorf("a dream briefing among the records: %+v", h.JSON200.Items)
	}
	oframes, oerrs, ostop, err := d.Stream(ctx, domain.OperatorTopic)
	if err != nil {
		return fmt.Errorf("the operator topic must stream without a session row: %w", err)
	}
	defer ostop()
	if r, err := d.Client.ForgetMemoryRecordWithResponse(ctx, briefing.Record.Id); err != nil || r.JSON200 == nil {
		return fmt.Errorf("forget the briefing: %+v (%w)", r, err)
	}
	if err := awaitTool(oframes, oerrs, "forget_record"); err != nil {
		return err
	}
	bad := "nonsense"
	if r, err := d.Client.DreamNowWithResponse(ctx, c.DreamNowJSONRequestBody{Realm: &bad}); err != nil || r.JSON400 == nil {
		return fmt.Errorf("an unknown realm → 400: %+v (%w)", r, err)
	}
	// The schedule (when the worker may start a dream): a missing file is the default;
	// a change is written and read back; a bad window is a 400; and with dreams off
	// an explicit "Dream now" still runs — the schedule binds the worker, not the operator.
	r2, err := d.Client.GetDreamSettingsWithResponse(ctx)
	if err != nil || r2.JSON200 == nil || !r2.JSON200.Enabled || r2.JSON200.IdleMinutes != 15 || r2.JSON200.Window != nil {
		return fmt.Errorf("the default schedule: %+v (%w)", r2, err)
	}
	defer func() { // leave the fixture as it was found
		if r, err := d.Client.PutDreamSettingsWithResponse(ctx, c.DreamSettings{Enabled: true, IdleMinutes: 15}); err != nil || r.JSON200 == nil {
			fmt.Fprintf(os.Stderr, "apiconformance: restore the dream schedule: %+v %v\n", r, err)
		}
	}()
	if r, err := d.Client.PutDreamSettingsWithResponse(ctx, c.DreamSettings{Enabled: false, IdleMinutes: 30, Window: &c.DreamWindow{Start: "22:00", End: "06:00"}}); err != nil || r.JSON200 == nil || r.JSON200.Enabled || r.JSON200.IdleMinutes != 30 || r.JSON200.Window == nil || r.JSON200.Window.End != "06:00" {
		return fmt.Errorf("the schedule is set: %+v (%w)", r, err)
	}
	for _, bad := range []c.DreamSettings{{Enabled: true, IdleMinutes: 2000}, {Enabled: true, IdleMinutes: 10, Window: &c.DreamWindow{Start: "9:00", End: "10:00"}}, {Enabled: true, Window: &c.DreamWindow{Start: "09:00", End: "09:00"}}} {
		if r, err := d.Client.PutDreamSettingsWithResponse(ctx, bad); err != nil || r.JSON400 == nil {
			return fmt.Errorf("schedule %+v must be refused with 400: %+v (%w)", bad, r, err)
		}
	}
	if r, err := d.Client.GetDreamSettingsWithResponse(ctx); err != nil || r.JSON200 == nil || r.JSON200.Enabled {
		return fmt.Errorf("read back: dreams off: %+v (%w)", r, err)
	}
	if r, err := d.Client.DreamNowWithResponse(ctx, c.DreamNowJSONRequestBody{}); err != nil || r.JSON200 == nil {
		return fmt.Errorf("the explicit Dream now still runs with dreams off: %+v (%w)", r, err)
	}
	return nil
}
