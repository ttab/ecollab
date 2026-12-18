package ecollab_test

import (
	"testing"
	"time"

	"github.com/ttab/ecollab"
)

// TestGenerationHandoverRoundTrip pins the close's JSON, with every
// field present, postponed or not.
func TestGenerationHandoverRoundTrip(t *testing.T) {
	since := time.Date(2026, 12, 18, 9, 30, 0, 0, time.UTC)

	cases := []struct {
		name string
		in   ecollab.GenerationHandover
		want string
	}{
		{
			name: "under way",
			in:   ecollab.GenerationHandover{To: 9, Since: since},
			want: `{"to":9,"since":"2026-12-18T09:30:00Z","postponed":false,"reason":""}`,
		},
		{
			name: "postponed",
			in: ecollab.GenerationHandover{
				To:        9,
				Since:     since,
				Postponed: true,
				Reason:    ecollab.HandoverPostponedRepositoryUnavailable,
			},
			want: `{"to":9,"since":"2026-12-18T09:30:00Z","postponed":true,` +
				`"reason":"repository_unavailable"}`,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			msg := ecollab.EncodeGenerationHandover(c.in)
			if msg != c.want {
				t.Errorf("encoded = %s, want %s", msg, c.want)
			}

			out, err := ecollab.DecodeGenerationHandover(msg)
			if err != nil {
				t.Fatalf("decode: %v", err)
			}

			if !out.Since.Equal(c.in.Since) || out.To != c.in.To ||
				out.Postponed != c.in.Postponed || out.Reason != c.in.Reason {
				t.Errorf("round trip = %+v, want %+v", out, c.in)
			}
		})
	}
}

// TestGenerationHandoverUnknownReason: a postponement reason this
// build does not know decodes as itself, in the close and in the
// event.
func TestGenerationHandoverUnknownReason(t *testing.T) {
	out, err := ecollab.DecodeGenerationHandover(
		`{"to":3,"since":"2026-12-18T09:30:00Z","postponed":true,"reason":"from_the_future"}`)
	if err != nil {
		t.Fatalf("decode the close: %v", err)
	}

	if out.Reason != "from_the_future" || out.To != 3 || !out.Postponed {
		t.Errorf("decoded close = %+v", out)
	}

	ev, err := ecollab.DecodeGenerationHandoverPostponed(
		[]byte(`{"reason":"from_the_future"}`))
	if err != nil {
		t.Fatalf("decode the event: %v", err)
	}

	if ev.Reason != "from_the_future" {
		t.Errorf("decoded event = %+v", ev)
	}
}

// TestGenerationHandoverEvents pins the two events' data and round
// trips them.
func TestGenerationHandoverEvents(t *testing.T) {
	announced := ecollab.GenerationHandoverAnnounced{
		To:     9,
		GateAt: time.Date(2026, 12, 18, 9, 30, 2, 0, time.UTC),
	}

	const wantAnnounced = `{"to":9,"gate_at":"2026-12-18T09:30:02Z"}`

	data := ecollab.EncodeGenerationHandoverAnnounced(announced)
	if string(data) != wantAnnounced {
		t.Errorf("announcement = %s, want %s", data, wantAnnounced)
	}

	gotAnnounced, err := ecollab.DecodeGenerationHandoverAnnounced(data)
	if err != nil {
		t.Fatalf("decode the announcement: %v", err)
	}

	if gotAnnounced.To != 9 || !gotAnnounced.GateAt.Equal(announced.GateAt) {
		t.Errorf("announcement round trip = %+v, want %+v", gotAnnounced, announced)
	}

	postponed := ecollab.GenerationHandoverPostponed{
		Reason: ecollab.HandoverPostponedReflectFailed,
	}

	const wantPostponed = `{"reason":"reflect_failed"}`

	data = ecollab.EncodeGenerationHandoverPostponed(postponed)
	if string(data) != wantPostponed {
		t.Errorf("postponement = %s, want %s", data, wantPostponed)
	}

	gotPostponed, err := ecollab.DecodeGenerationHandoverPostponed(data)
	if err != nil {
		t.Fatalf("decode the postponement: %v", err)
	}

	if gotPostponed != postponed {
		t.Errorf("postponement round trip = %+v, want %+v", gotPostponed, postponed)
	}

	if _, err := ecollab.DecodeGenerationHandoverPostponed([]byte(`{}`)); err == nil {
		t.Error("a postponement without a reason decoded")
	}
}

// TestSessionTerminatedSuperseded: a superseded end carries the
// generation the session was handed to; every other end leaves it
// out.
func TestSessionTerminatedSuperseded(t *testing.T) {
	in := ecollab.SessionTerminated{
		Reason:      ecollab.TerminateReasonSuperseded,
		Version:     14,
		SessionID:   "01K6HA2B7C9D3E5F8G0H1J4K6M",
		StateVector: []byte{1, 2},
		DeleteSet:   []byte{0, 0},
		Generation:  9,
	}

	const want = `{"reason":"superseded","version":14,` +
		`"session_id":"01K6HA2B7C9D3E5F8G0H1J4K6M","state_vector":"AQI=",` +
		`"delete_set":"AAA=","generation":9}`

	msg := ecollab.EncodeSessionTerminated(in)
	if msg != want {
		t.Errorf("encoded = %s, want %s", msg, want)
	}

	out, err := ecollab.DecodeSessionTerminated(msg)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if out.Reason != in.Reason || out.Generation != 9 || out.Version != 14 {
		t.Errorf("decoded = %+v", out)
	}

	// A handover that wrote no version carries no state.
	const stateless = `{"reason":"superseded","session_id":"01K6HA2B7C9D3E5F8G0H1J4K6M","generation":9}`

	if got := ecollab.EncodeSessionTerminated(ecollab.SessionTerminated{
		Reason:     ecollab.TerminateReasonSuperseded,
		SessionID:  "01K6HA2B7C9D3E5F8G0H1J4K6M",
		Generation: 9,
	}); got != stateless {
		t.Errorf("stateless = %s, want %s", got, stateless)
	}

	const idle = `{"reason":"exclusive_idle","version":3}`

	if got := ecollab.EncodeSessionTerminated(ecollab.SessionTerminated{
		Reason:  ecollab.TerminateReasonExclusiveIdle,
		Version: 3,
	}); got != idle {
		t.Errorf("exclusive idle = %s, want %s", got, idle)
	}
}

// TestUpdateRefusedHandoverInProgress: the gate's refusal decodes.
func TestUpdateRefusedHandoverInProgress(t *testing.T) {
	m, err := ecollab.DecodeUpdateRefused([]byte(`{"reason":"handover_in_progress"}`))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if m.Reason != ecollab.UpdateRefusedHandoverInProgress {
		t.Errorf("reason = %q, want %q", m.Reason, ecollab.UpdateRefusedHandoverInProgress)
	}
}
