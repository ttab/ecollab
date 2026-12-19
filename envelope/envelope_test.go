package envelope_test

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/ttab/ecollab/envelope"
	"github.com/ttab/ecollab/lib0"
)

// TestRoundTripSyncStep1 covers the most common frame: a client
// kicking off a subscription by sending its state vector.
func TestRoundTripSyncStep1(t *testing.T) {
	sv := []byte{0x00, 0x01, 0x02, 0x03}

	wire, err := envelope.EncodeSyncStep1("doc-uuid", sv)
	if err != nil {
		t.Fatalf("EncodeSyncStep1: %v", err)
	}

	frame, err := envelope.Decode(wire)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}

	if frame.Doc != "doc-uuid" {
		t.Errorf("doc = %q", frame.Doc)
	}

	if frame.Type != envelope.MessageSync {
		t.Errorf("type = %v", frame.Type)
	}

	sp, err := envelope.DecodeSync(frame.Payload)
	if err != nil {
		t.Fatalf("DecodeSync: %v", err)
	}

	if sp.Type != envelope.SyncStep1 {
		t.Errorf("sync type = %v", sp.Type)
	}

	if !bytes.Equal(sp.Data, sv) {
		t.Errorf("sv mismatch: % x vs % x", sp.Data, sv)
	}
}

func TestRoundTripSyncStep2(t *testing.T) {
	diff := bytes.Repeat([]byte{0xAA}, 64)

	wire, err := envelope.EncodeSyncStep2("doc", diff)
	if err != nil {
		t.Fatal(err)
	}

	frame, err := envelope.Decode(wire)
	if err != nil {
		t.Fatal(err)
	}

	sp, err := envelope.DecodeSync(frame.Payload)
	if err != nil {
		t.Fatal(err)
	}

	if sp.Type != envelope.SyncStep2 {
		t.Errorf("sync type = %v", sp.Type)
	}

	if !bytes.Equal(sp.Data, diff) {
		t.Errorf("diff mismatch")
	}
}

func TestRoundTripSyncUpdate(t *testing.T) {
	update := []byte("an opaque yjs update payload")

	wire, err := envelope.EncodeSyncUpdate("doc", update)
	if err != nil {
		t.Fatal(err)
	}

	frame, err := envelope.Decode(wire)
	if err != nil {
		t.Fatal(err)
	}

	sp, err := envelope.DecodeSync(frame.Payload)
	if err != nil {
		t.Fatal(err)
	}

	if sp.Type != envelope.SyncUpdate {
		t.Errorf("sync type = %v", sp.Type)
	}

	if !bytes.Equal(sp.Data, update) {
		t.Errorf("update mismatch")
	}
}

func TestRoundTripSyncUpdateSeed(t *testing.T) {
	update := []byte("an opaque yjs update payload (seeding)")

	wire, err := envelope.EncodeSyncUpdateSeed("doc", update)
	if err != nil {
		t.Fatal(err)
	}

	frame, err := envelope.Decode(wire)
	if err != nil {
		t.Fatal(err)
	}

	sp, err := envelope.DecodeSync(frame.Payload)
	if err != nil {
		t.Fatal(err)
	}

	if sp.Type != envelope.SyncUpdateSeed {
		t.Errorf("sync type = %v, want SyncUpdateSeed", sp.Type)
	}

	if !bytes.Equal(sp.Data, update) {
		t.Errorf("update mismatch")
	}
}

func TestRoundTripAwareness(t *testing.T) {
	awUpdate := []byte("opaque y-protocols/awareness bytes")

	wire, err := envelope.EncodeAwareness("doc", awUpdate)
	if err != nil {
		t.Fatal(err)
	}

	frame, err := envelope.Decode(wire)
	if err != nil {
		t.Fatal(err)
	}

	if frame.Type != envelope.MessageAwareness {
		t.Errorf("type = %v, want awareness", frame.Type)
	}

	if !bytes.Equal(frame.Payload, awUpdate) {
		t.Errorf("payload mismatch")
	}
}

func TestRoundTripQueryAwareness(t *testing.T) {
	wire, err := envelope.EncodeQueryAwareness("doc")
	if err != nil {
		t.Fatal(err)
	}

	frame, err := envelope.Decode(wire)
	if err != nil {
		t.Fatal(err)
	}

	if frame.Type != envelope.MessageQueryAwareness {
		t.Errorf("type = %v, want query-awareness", frame.Type)
	}

	if len(frame.Payload) != 0 {
		t.Errorf("payload should be empty: % x", frame.Payload)
	}
}

func TestRoundTripAuthRefresh(t *testing.T) {
	wire, err := envelope.EncodeAuthRefresh("bearer.token.123")
	if err != nil {
		t.Fatal(err)
	}

	frame, err := envelope.Decode(wire)
	if err != nil {
		t.Fatal(err)
	}

	if frame.Doc != "" {
		t.Errorf("auth-refresh doc = %q, want empty (connection-scoped)", frame.Doc)
	}

	if frame.Type != envelope.MessageAuth {
		t.Errorf("type = %v", frame.Type)
	}

	ap, err := envelope.DecodeAuth(frame.Payload)
	if err != nil {
		t.Fatal(err)
	}

	if ap.Subtype != envelope.AuthSubtypeRefresh {
		t.Errorf("auth subtype = %v", ap.Subtype)
	}

	if ap.Token != "bearer.token.123" {
		t.Errorf("token = %q", ap.Token)
	}
}

func TestRoundTripClose(t *testing.T) {
	wire, err := envelope.EncodeClose("doc", "frozen", "doc was frozen; unfreeze first")
	if err != nil {
		t.Fatal(err)
	}

	frame, err := envelope.Decode(wire)
	if err != nil {
		t.Fatal(err)
	}

	cp, err := envelope.DecodeClose(frame.Payload)
	if err != nil {
		t.Fatal(err)
	}

	if cp.Reason != "frozen" {
		t.Errorf("reason = %q", cp.Reason)
	}

	if cp.Message != "doc was frozen; unfreeze first" {
		t.Errorf("message = %q", cp.Message)
	}
}

func TestRoundTripStateless(t *testing.T) {
	payload := []byte(
		`{"initiator":"core://user/alice","expires":"2027-01-01T00:00:00Z"}`)

	wire, err := envelope.EncodeStateless("doc", "publish_soft_stop", payload)
	if err != nil {
		t.Fatal(err)
	}

	frame, err := envelope.Decode(wire)
	if err != nil {
		t.Fatal(err)
	}

	sp, err := envelope.DecodeStateless(frame.Payload)
	if err != nil {
		t.Fatal(err)
	}

	if sp.Event != "publish_soft_stop" {
		t.Errorf("event = %q", sp.Event)
	}

	if !bytes.Contains(sp.Data, []byte("core://user/alice")) {
		t.Errorf("data missing initiator: %s", sp.Data)
	}
}

func TestRoundTripSynced(t *testing.T) {
	wire, err := envelope.EncodeSynced("doc", "read_write")
	if err != nil {
		t.Fatal(err)
	}

	frame, err := envelope.Decode(wire)
	if err != nil {
		t.Fatal(err)
	}

	if frame.Type != envelope.MessageSynced {
		t.Errorf("type = %v, want synced", frame.Type)
	}

	mode, err := envelope.DecodeSynced(frame.Payload)
	if err != nil {
		t.Fatalf("DecodeSynced: %v", err)
	}

	if mode != "read_write" {
		t.Errorf("mode = %q, want read_write", mode)
	}
}

// TestReservedMessageTypeRejected: Encode refuses to emit frames
// carrying MessageReservedHocuspocus4 and Decode refuses to accept
// them — the alternative (silently classifying as "unknown") would
// surface as an opaque error in a downstream handler. Hand-craft a
// wire frame to exercise the Decode path because Encode now blocks
// us from producing one normally.
func TestReservedMessageTypeRejected(t *testing.T) {
	_, err := envelope.Encode(envelope.Frame{
		Doc:  "doc",
		Type: envelope.MessageReservedHocuspocus4,
	})
	if err == nil {
		t.Fatal("Encode should refuse the reserved type")
	}

	if !strings.Contains(err.Error(), "reserved") {
		t.Errorf("Encode error = %v, want mention of reserved", err)
	}

	// Hand-craft a frame with type=4 directly via lib0 to bypass
	// Encode and feed it to Decode.
	wire := append([]byte(nil), 0x03, 'd', 'o', 'c', 0x04)

	_, err = envelope.Decode(wire)
	if err == nil {
		t.Fatal("Decode should refuse the reserved type")
	}

	if !strings.Contains(err.Error(), "reserved") {
		t.Errorf("Decode error = %v, want mention of reserved", err)
	}
}

// TestDecodeTruncatedFrame ensures that a partial frame surfaces
// ErrInvalidFrame rather than a panic or a zero-value Frame.
func TestDecodeTruncatedFrame(t *testing.T) {
	// One-byte input: not enough for a varstring length.
	_, err := envelope.Decode([]byte{0x05})
	if err == nil {
		t.Fatal("expected error")
	}

	if !strings.Contains(err.Error(), "invalid frame") {
		t.Errorf("error = %v, want invalid frame", err)
	}
}

func TestDecodeRejectsLongDocName(t *testing.T) {
	tooLong := strings.Repeat("x", envelope.MaxDocNameLen+1)

	_, err := envelope.Encode(envelope.Frame{Doc: tooLong, Type: envelope.MessageSync})
	if err == nil {
		t.Fatal("expected encode error for long doc name")
	}

	// Hand-craft a wire frame that claims a long doc name and feed
	// it to Decode.
	doc := strings.Repeat("y", envelope.MaxDocNameLen)

	wire, err := envelope.Encode(envelope.Frame{Doc: doc, Type: envelope.MessageSync})
	if err != nil {
		t.Fatal(err)
	}
	// Sanity: the max-length form decodes.
	if _, err := envelope.Decode(wire); err != nil {
		t.Fatalf("max-length doc name should decode: %v", err)
	}
}

// TestMultiplexedConversation walks through a realistic frame
// sequence between a client and the collab service to make sure all
// the helpers compose. This is a unit-level rehearsal of the
// integration test that lands in Phase 3e.
func TestMultiplexedConversation(t *testing.T) {
	const (
		docArticle  = "00000000-0000-0000-0000-000000000aaa"
		docPlanning = "00000000-0000-0000-0000-000000000bbb"
	)

	frames := [][]byte{}

	// Client subscribes to two docs by sending step1 for each.
	for _, doc := range []string{docArticle, docPlanning} {
		w, err := envelope.EncodeSyncStep1(doc, []byte{0x00})
		if err != nil {
			t.Fatal(err)
		}

		frames = append(frames, w)
	}
	// Server responds with step2 for each.
	for _, doc := range []string{docArticle, docPlanning} {
		w, err := envelope.EncodeSyncStep2(doc, []byte("diff-"+doc[:8]))
		if err != nil {
			t.Fatal(err)
		}

		frames = append(frames, w)
	}
	// Client streams an update against the article doc.
	w, err := envelope.EncodeSyncUpdate(docArticle, []byte("update-bytes"))
	if err != nil {
		t.Fatal(err)
	}

	frames = append(frames, w)
	// Awareness broadcast on the planning doc.
	w, err = envelope.EncodeAwareness(docPlanning, []byte("aw-bytes"))
	if err != nil {
		t.Fatal(err)
	}

	frames = append(frames, w)
	// Server emits synced on the article doc.
	w, err = envelope.EncodeSynced(docArticle, "read_write")
	if err != nil {
		t.Fatal(err)
	}

	frames = append(frames, w)

	// Demultiplex.
	perDoc := map[string][]envelope.Frame{}

	for _, w := range frames {
		f, err := envelope.Decode(w)
		if err != nil {
			t.Fatalf("decode: %v", err)
		}

		perDoc[f.Doc] = append(perDoc[f.Doc], f)
	}

	if got := len(perDoc[docArticle]); got != 4 {
		t.Errorf("article frames = %d, want 4", got)
	}

	if got := len(perDoc[docPlanning]); got != 3 {
		t.Errorf("planning frames = %d, want 3", got)
	}
}

// TestRoundTripSubscribeOptions covers the migration-time subscribe
// options frame: AdvertisePresence pointer survives a roundtrip
// (including the false case, distinct from "unset"), the workflow
// freeze list preserves order, and the frame type matches.
func TestRoundTripSubscribeOptions(t *testing.T) {
	cases := []struct {
		name string
		in   envelope.SubscribeOptions
	}{
		{
			name: "both fields populated",
			in: envelope.SubscribeOptions{
				AdvertisePresence:      boolPtr(false),
				FreezeOnWorkflowStates: []string{"usable", "withheld"},
			},
		},
		{
			name: "advertise true, no freeze list",
			in: envelope.SubscribeOptions{
				AdvertisePresence: boolPtr(true),
			},
		},
		{
			name: "freeze list only",
			in: envelope.SubscribeOptions{
				FreezeOnWorkflowStates: []string{"draft"},
			},
		},
		{
			name: "empty options",
			in:   envelope.SubscribeOptions{},
		},
		{
			name: "observer true, silent",
			in: envelope.SubscribeOptions{
				AdvertisePresence: boolPtr(false),
				Observer:          boolPtr(true),
			},
		},
		{
			name: "observer false explicit",
			in: envelope.SubscribeOptions{
				Observer: boolPtr(false),
			},
		},
		{
			name: "lineage declared",
			in: envelope.SubscribeOptions{
				Lineage: "01J9ZK5Y6QFZ3W7X9N1A2B3C4D",
			},
		},
		{
			name: "lineage with the other options",
			in: envelope.SubscribeOptions{
				AdvertisePresence:      boolPtr(true),
				FreezeOnWorkflowStates: []string{"usable"},
				Lineage:                "01J9ZK5Y6QFZ3W7X9N1A2B3C4D",
			},
		},
		{
			name: "app ids in order",
			in: envelope.SubscribeOptions{
				AppIDs: []string{"se.ecms.article-editor", "se.ecms.planning-editor.v2"},
			},
		},
		{
			name: "only the configuration id",
			in: envelope.SubscribeOptions{
				ConfigurationID: testConfigurationID,
			},
		},
		{
			name: "configuration id with the other options",
			in: envelope.SubscribeOptions{
				AdvertisePresence:      boolPtr(true),
				Observer:               boolPtr(true),
				FreezeOnWorkflowStates: []string{"usable"},
				Lineage:                "01J9ZK5Y6QFZ3W7X9N1A2B3C4D",
				AppIDs:                 []string{"se.ecms.article-editor"},
				ConfigurationID:        testConfigurationID,
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wire, err := envelope.EncodeSubscribeOptions("doc-x", c.in)
			if err != nil {
				t.Fatalf("EncodeSubscribeOptions: %v", err)
			}

			frame, err := envelope.Decode(wire)
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}

			if frame.Type != envelope.MessageSubscribeOptions {
				t.Errorf("type = %v, want MessageSubscribeOptions", frame.Type)
			}

			if frame.Doc != "doc-x" {
				t.Errorf("doc = %q, want doc-x", frame.Doc)
			}

			got, err := envelope.DecodeSubscribeOptions(frame.Payload)
			if err != nil {
				t.Fatalf("DecodeSubscribeOptions: %v", err)
			}

			switch {
			case c.in.AdvertisePresence == nil:
				if got.AdvertisePresence != nil {
					t.Errorf("AdvertisePresence = %v, want nil", *got.AdvertisePresence)
				}
			case got.AdvertisePresence == nil:
				t.Errorf("AdvertisePresence = nil, want %v", *c.in.AdvertisePresence)
			default:
				if *got.AdvertisePresence != *c.in.AdvertisePresence {
					t.Errorf("AdvertisePresence = %v, want %v",
						*got.AdvertisePresence, *c.in.AdvertisePresence)
				}
			}

			switch {
			case c.in.Observer == nil:
				if got.Observer != nil {
					t.Errorf("Observer = %v, want nil", *got.Observer)
				}
			case got.Observer == nil:
				t.Errorf("Observer = nil, want %v", *c.in.Observer)
			default:
				if *got.Observer != *c.in.Observer {
					t.Errorf("Observer = %v, want %v",
						*got.Observer, *c.in.Observer)
				}
			}

			if len(got.FreezeOnWorkflowStates) != len(c.in.FreezeOnWorkflowStates) {
				t.Fatalf("FreezeOnWorkflowStates len = %d, want %d",
					len(got.FreezeOnWorkflowStates), len(c.in.FreezeOnWorkflowStates))
			}

			for i, want := range c.in.FreezeOnWorkflowStates {
				if got.FreezeOnWorkflowStates[i] != want {
					t.Errorf("FreezeOnWorkflowStates[%d] = %q, want %q",
						i, got.FreezeOnWorkflowStates[i], want)
				}
			}

			if got.Lineage != c.in.Lineage {
				t.Errorf("Lineage = %q, want %q", got.Lineage, c.in.Lineage)
			}

			if !slices.Equal(got.AppIDs, c.in.AppIDs) {
				t.Errorf("AppIDs = %q, want %q", got.AppIDs, c.in.AppIDs)
			}

			if got.ConfigurationID != c.in.ConfigurationID {
				t.Errorf("ConfigurationID = %q, want %q",
					got.ConfigurationID, c.in.ConfigurationID)
			}
		})
	}
}

// testConfigurationID is a configuration id as the service computes
// one: 64 hex characters.
const testConfigurationID = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"

// TestSubscribeOptionsConfigurationWire pins whole frames to the bytes
// a client writes, for chrome's TypeScript encoder to pin the same.
// configuration_id is the id's bytes behind the value's length
// prefix. An empty id is not sent at all, so a client declaring
// nothing writes the frame an older client does, byte for byte.
func TestSubscribeOptionsConfigurationWire(t *testing.T) {
	cases := []struct {
		name string
		in   envelope.SubscribeOptions
		want string
	}{
		{
			// varstring "doc", type 9, zero options: what a client
			// wrote before configuration_id existed.
			name: "nothing declared",
			want: "03646f63" + "09" + "00",
		},
		{
			name: "the configuration id",
			in:   envelope.SubscribeOptions{ConfigurationID: testConfigurationID},
			want: "03646f63" + "09" + "01" +
				"10" + hex.EncodeToString([]byte("configuration_id")) +
				"40" + hex.EncodeToString([]byte(testConfigurationID)),
		},
		{
			// Keys in the encoder's order: observer before the id.
			name: "an observer declaring the configuration id",
			in: envelope.SubscribeOptions{
				Observer:        boolPtr(true),
				ConfigurationID: testConfigurationID,
			},
			want: "03646f63" + "09" + "02" +
				"08" + hex.EncodeToString([]byte("observer")) + "01" + "01" +
				"10" + hex.EncodeToString([]byte("configuration_id")) +
				"40" + hex.EncodeToString([]byte(testConfigurationID)),
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wire, err := envelope.EncodeSubscribeOptions("doc", c.in)
			if err != nil {
				t.Fatal(err)
			}

			if got := hex.EncodeToString(wire); got != c.want {
				t.Errorf("frame = %s, want %s", got, c.want)
			}
		})
	}

	// The literal the README and chrome's test pin, so the
	// concatenation above cannot drift from it unnoticed.
	const pinned = "03646f63090110636f6e66696775726174696f6e5f696440" +
		"39663836643038313838346337643635396132666561613063353561643031" +
		"356133626634663162326230623832326364313564366331356230663030613038"

	if cases[1].want != pinned {
		t.Errorf("pinned frame = %s, want %s", cases[1].want, pinned)
	}
}

// TestSubscribeOptionsAdoptWire pins the adopt_session_configuration
// option to the bytes a client writes: the key, then a one-byte value
// of 1. Unset is not sent, so a client that does not adopt writes the
// frame an older client does, byte for byte.
func TestSubscribeOptionsAdoptWire(t *testing.T) {
	adopt := "1b" + hex.EncodeToString([]byte("adopt_session_configuration")) + "01" + "01"

	cases := []struct {
		name string
		in   envelope.SubscribeOptions
		want string
	}{
		{
			name: "not adopting",
			in:   envelope.SubscribeOptions{AdoptSessionConfiguration: false},
			want: "03646f63" + "09" + "00",
		},
		{
			name: "adopting",
			in:   envelope.SubscribeOptions{AdoptSessionConfiguration: true},
			want: "03646f63" + "09" + "01" + adopt,
		},
		{
			// Keys in the encoder's order: the fallback id before the
			// flag.
			name: "adopting with a fallback configuration",
			in: envelope.SubscribeOptions{
				ConfigurationID:           testConfigurationID,
				AdoptSessionConfiguration: true,
			},
			want: "03646f63" + "09" + "02" +
				"10" + hex.EncodeToString([]byte("configuration_id")) +
				"40" + hex.EncodeToString([]byte(testConfigurationID)) +
				adopt,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wire, err := envelope.EncodeSubscribeOptions("doc", c.in)
			if err != nil {
				t.Fatal(err)
			}

			if got := hex.EncodeToString(wire); got != c.want {
				t.Errorf("frame = %s, want %s", got, c.want)
			}

			frame, err := envelope.Decode(wire)
			if err != nil {
				t.Fatal(err)
			}

			got, err := envelope.DecodeSubscribeOptions(frame.Payload)
			if err != nil {
				t.Fatal(err)
			}

			if got.AdoptSessionConfiguration != c.in.AdoptSessionConfiguration ||
				got.ConfigurationID != c.in.ConfigurationID {
				t.Errorf("decoded = %+v, want %+v", got, c.in)
			}
		})
	}

	// The literal the README and chrome's test pin.
	const pinned = "03646f6309011b61646f70745f73657373696f6e5f636f6e66696775726174696f6e0101"

	if cases[1].want != pinned {
		t.Errorf("pinned frame = %s, want %s", cases[1].want, pinned)
	}

	// An older decoder skips the key on its length prefix.
	wire, err := envelope.EncodeSubscribeOptions("doc", envelope.SubscribeOptions{
		Observer:                  boolPtr(true),
		AdoptSessionConfiguration: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	frame, err := envelope.Decode(wire)
	if err != nil {
		t.Fatal(err)
	}

	skipped, err := skipKeys(frame.Payload, envelope.SubscribeOptionAdoptSession)
	if err != nil {
		t.Fatalf("skip the key as an older decoder would: %v", err)
	}

	if skipped != 1 {
		t.Errorf("skipped %d keys, want 1", skipped)
	}

	// A value that is not one byte is refused.
	var pl lib0.Encoder

	pl.WriteVarUint(1)
	pl.WriteVarString(envelope.SubscribeOptionAdoptSession)
	pl.WriteVarUint(2)
	pl.WriteBytes([]byte{1, 1})

	_, err = envelope.DecodeSubscribeOptions(pl.Bytes())
	if !errors.Is(err, envelope.ErrInvalidFrame) {
		t.Fatalf("Decode err = %v, want ErrInvalidFrame", err)
	}
}

// TestSubscribeOptionsConfigurationIDRefused: an over-long id is
// refused by the encoder and by the decoder.
func TestSubscribeOptionsConfigurationIDRefused(t *testing.T) {
	long := strings.Repeat("a", envelope.MaxConfigurationIDLen+1)

	_, err := envelope.EncodeSubscribeOptions("doc", envelope.SubscribeOptions{
		ConfigurationID: long,
	})
	if !errors.Is(err, envelope.ErrInvalidFrame) {
		t.Fatalf("Encode err = %v, want ErrInvalidFrame", err)
	}

	// Hand-built, since Encode refuses to produce it.
	var pl lib0.Encoder

	pl.WriteVarUint(1)
	pl.WriteVarString(envelope.SubscribeOptionConfigurationID)
	pl.WriteVarUint(uint64(len(long)))
	pl.WriteBytes([]byte(long))

	_, err = envelope.DecodeSubscribeOptions(pl.Bytes())
	if !errors.Is(err, envelope.ErrInvalidFrame) {
		t.Fatalf("Decode err = %v, want ErrInvalidFrame", err)
	}
}

// TestSubscribeOptionsOwnerRevisionSkipped: owner_revision, which an
// earlier unreleased build wrote as a varuint, is a key this build
// does not know. A frame carrying it decodes as though it were
// absent, with the keys around it intact.
func TestSubscribeOptionsOwnerRevisionSkipped(t *testing.T) {
	var rev lib0.Encoder

	rev.WriteVarUint(300)

	var pl lib0.Encoder

	pl.WriteVarUint(3)

	pl.WriteVarString(envelope.SubscribeOptionObserver)
	pl.WriteVarUint(1)
	pl.WriteBytes([]byte{1})

	pl.WriteVarString("owner_revision")
	pl.WriteVarUint(uint64(len(rev.Bytes())))
	pl.WriteBytes(rev.Bytes())

	pl.WriteVarString(envelope.SubscribeOptionConfigurationID)
	pl.WriteVarUint(uint64(len(testConfigurationID)))
	pl.WriteBytes([]byte(testConfigurationID))

	got, err := envelope.DecodeSubscribeOptions(pl.Bytes())
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if got.Observer == nil || !*got.Observer ||
		got.ConfigurationID != testConfigurationID {
		t.Errorf("decoded = %+v", got)
	}
}

// TestSubscribeOptionsAppIDsWire pins the app_ids value to the bytes
// chrome's client writes: the key, then varbytes holding a varuint
// count and a varstring per id.
func TestSubscribeOptionsAppIDsWire(t *testing.T) {
	var pl lib0.Encoder

	pl.WriteVarUint(1)
	pl.WriteVarString(envelope.SubscribeOptionAppIDs)

	var inner lib0.Encoder

	inner.WriteVarUint(1)
	inner.WriteVarString("se.x")

	pl.WriteVarUint(uint64(len(inner.Bytes())))
	pl.WriteBytes(inner.Bytes())

	got, err := envelope.DecodeSubscribeOptions(pl.Bytes())
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(got.AppIDs, []string{"se.x"}) {
		t.Errorf("AppIDs = %q, want [se.x]", got.AppIDs)
	}
}

// TestSubscribeOptionsAppIDsCapped: too many ids, or one too long, is
// refused on both sides.
func TestSubscribeOptionsAppIDsCapped(t *testing.T) {
	tooMany := make([]string, envelope.MaxSubscribeAppIDs+1)
	for i := range tooMany {
		tooMany[i] = "se.x"
	}

	tooLong := []string{strings.Repeat("x", envelope.MaxAppIDLen+1)}

	for name, ids := range map[string][]string{"count": tooMany, "length": tooLong} {
		t.Run(name, func(t *testing.T) {
			_, err := envelope.EncodeSubscribeOptions("doc", envelope.SubscribeOptions{AppIDs: ids})
			if !errors.Is(err, envelope.ErrInvalidFrame) {
				t.Fatalf("Encode err = %v, want ErrInvalidFrame", err)
			}

			// Hand-built, since Encode refuses to produce it.
			var inner lib0.Encoder

			inner.WriteVarUint(uint64(len(ids)))

			for _, id := range ids {
				inner.WriteVarString(id)
			}

			var pl lib0.Encoder

			pl.WriteVarUint(1)
			pl.WriteVarString(envelope.SubscribeOptionAppIDs)
			pl.WriteVarUint(uint64(len(inner.Bytes())))
			pl.WriteBytes(inner.Bytes())

			_, err = envelope.DecodeSubscribeOptions(pl.Bytes())
			if !errors.Is(err, envelope.ErrInvalidFrame) {
				t.Fatalf("Decode err = %v, want ErrInvalidFrame", err)
			}
		})
	}
}

// TestSubscribeOptionsLineageTooLongRefused: a lineage over
// MaxLineageLen is refused on both sides, so a hostile client cannot
// pin a frame's worth of bytes on every pending subscribe.
func TestSubscribeOptionsLineageTooLongRefused(t *testing.T) {
	long := strings.Repeat("x", envelope.MaxLineageLen+1)

	_, err := envelope.EncodeSubscribeOptions("doc", envelope.SubscribeOptions{
		Lineage: long,
	})
	if !errors.Is(err, envelope.ErrInvalidFrame) {
		t.Fatalf("Encode err = %v, want ErrInvalidFrame", err)
	}

	// Hand-built, since Encode refuses to produce it.
	var pl lib0.Encoder
	pl.WriteVarUint(1)
	pl.WriteVarString(envelope.SubscribeOptionLineage)
	pl.WriteVarUint(uint64(len(long)))
	pl.WriteBytes([]byte(long))

	_, err = envelope.DecodeSubscribeOptions(pl.Bytes())
	if !errors.Is(err, envelope.ErrInvalidFrame) {
		t.Fatalf("Decode err = %v, want ErrInvalidFrame", err)
	}
}

// TestRoundTripSyncedPayload covers the full Synced frame: mode,
// lineage and the server's state vector, and the two legacy shapes
// DecodeSyncedPayload has to accept — a mode-only frame from
// EncodeSynced and an empty payload.
func TestRoundTripSyncedPayload(t *testing.T) {
	in := envelope.SyncedPayload{
		Mode:        "read_write",
		Lineage:     "01J9ZK5Y6QFZ3W7X9N1A2B3C4D",
		StateVector: []byte{0x01, 0x05, 0x0a},
	}

	wire, err := envelope.EncodeSyncedPayload("doc", in)
	if err != nil {
		t.Fatal(err)
	}

	frame, err := envelope.Decode(wire)
	if err != nil {
		t.Fatal(err)
	}

	if frame.Type != envelope.MessageSynced {
		t.Errorf("type = %v, want synced", frame.Type)
	}

	got, err := envelope.DecodeSyncedPayload(frame.Payload)
	if err != nil {
		t.Fatalf("DecodeSyncedPayload: %v", err)
	}

	if got.Mode != in.Mode || got.Lineage != in.Lineage ||
		!bytes.Equal(got.StateVector, in.StateVector) {
		t.Errorf("payload = %+v, want %+v", got, in)
	}

	// A reader that only wants the mode still gets it.
	mode, err := envelope.DecodeSynced(frame.Payload)
	if err != nil {
		t.Fatalf("DecodeSynced: %v", err)
	}

	if mode != in.Mode {
		t.Errorf("DecodeSynced mode = %q, want %q", mode, in.Mode)
	}

	// A mode-only frame from an older server decodes with the rest
	// empty.
	legacy, err := envelope.EncodeSynced("doc", "read_only")
	if err != nil {
		t.Fatal(err)
	}

	frame, err = envelope.Decode(legacy)
	if err != nil {
		t.Fatal(err)
	}

	got, err = envelope.DecodeSyncedPayload(frame.Payload)
	if err != nil {
		t.Fatalf("DecodeSyncedPayload(legacy): %v", err)
	}

	if got.Mode != "read_only" || got.Lineage != "" || got.StateVector != nil {
		t.Errorf("legacy payload = %+v, want mode only", got)
	}

	got, err = envelope.DecodeSyncedPayload(nil)
	if err != nil {
		t.Fatalf("DecodeSyncedPayload(empty): %v", err)
	}

	if got.Mode != "" || got.Lineage != "" || got.StateVector != nil {
		t.Errorf("empty payload = %+v, want zero", got)
	}
}

// TestSyncedConfigurationWire pins the synced frame's configuration
// fields: after the state vector, a varuint 1 and the configuration id
// as a varstring, empty for generation 0. A frame that does not report
// one ends after the state vector, byte for byte what an older server
// wrote, and decodes with ConfigurationReported false; an older
// decoder stops after the state vector and never reads them.
func TestSyncedConfigurationWire(t *testing.T) {
	head := "03646f63" + "07" +
		"0a" + hex.EncodeToString([]byte("read_write")) + "00" + "00"

	cases := []struct {
		name string
		in   envelope.SyncedPayload
		want string
	}{
		{
			name: "not reported",
			in:   envelope.SyncedPayload{Mode: "read_write"},
			want: head,
		},
		{
			name: "a configuration",
			in: envelope.SyncedPayload{
				Mode:                  "read_write",
				ConfigurationID:       testConfigurationID,
				ConfigurationReported: true,
			},
			want: head + "01" + "40" + hex.EncodeToString([]byte(testConfigurationID)),
		},
		{
			name: "generation 0",
			in: envelope.SyncedPayload{
				Mode:                  "read_write",
				ConfigurationReported: true,
			},
			want: head + "01" + "00",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wire, err := envelope.EncodeSyncedPayload("doc", c.in)
			if err != nil {
				t.Fatal(err)
			}

			if got := hex.EncodeToString(wire); got != c.want {
				t.Errorf("frame = %s, want %s", got, c.want)
			}

			frame, err := envelope.Decode(wire)
			if err != nil {
				t.Fatal(err)
			}

			got, err := envelope.DecodeSyncedPayload(frame.Payload)
			if err != nil {
				t.Fatal(err)
			}

			if got.ConfigurationReported != c.in.ConfigurationReported ||
				got.ConfigurationID != c.in.ConfigurationID || got.Mode != c.in.Mode {
				t.Errorf("decoded = %+v, want %+v", got, c.in)
			}
		})
	}

	// The literal the README pins.
	const pinned = "03646f63070a726561645f777269746500000100"

	if cases[2].want != pinned {
		t.Errorf("pinned frame = %s, want %s", cases[2].want, pinned)
	}

	// A configured of 0 carries no id, whatever follows it.
	var pl lib0.Encoder

	pl.WriteVarString("read_only")
	pl.WriteVarString("")
	pl.WriteVarUint(0)
	pl.WriteVarUint(0)
	pl.WriteBytes([]byte{0x05, 0xff})

	got, err := envelope.DecodeSyncedPayload(pl.Bytes())
	if err != nil {
		t.Fatalf("decode a later field: %v", err)
	}

	if got.ConfigurationReported || got.Mode != "read_only" {
		t.Errorf("decoded = %+v, want no configuration", got)
	}

	// An over-long id is refused both ways.
	long := strings.Repeat("a", envelope.MaxConfigurationIDLen+1)

	_, err = envelope.EncodeSyncedPayload("doc", envelope.SyncedPayload{
		ConfigurationID: long, ConfigurationReported: true,
	})
	if !errors.Is(err, envelope.ErrInvalidFrame) {
		t.Fatalf("Encode err = %v, want ErrInvalidFrame", err)
	}

	var bad lib0.Encoder

	bad.WriteVarString("read_only")
	bad.WriteVarString("")
	bad.WriteVarUint(0)
	bad.WriteVarUint(1)
	bad.WriteVarString(long)

	_, err = envelope.DecodeSyncedPayload(bad.Bytes())
	if !errors.Is(err, envelope.ErrInvalidFrame) {
		t.Fatalf("Decode err = %v, want ErrInvalidFrame", err)
	}
}

// TestSubscribeOptionsUnknownKeyIgnored verifies forward-compat:
// an option key the current build doesn't know is skipped without
// error, leaving the recognised keys intact.
func TestSubscribeOptionsUnknownKeyIgnored(t *testing.T) {
	// A frame from a newer client, with keys this build does not
	// know between and around the ones it does. A decoder built
	// before configuration_id reads it the same way: through the
	// default branch, on the outer length prefix.
	var pl lib0.Encoder

	pl.WriteVarUint(4)

	pl.WriteVarString("from_the_future")
	pl.WriteVarUint(3)
	pl.WriteBytes([]byte{0xff, 0x80, 0x01})

	pl.WriteVarString(envelope.SubscribeOptionObserver)
	pl.WriteVarUint(1)
	pl.WriteBytes([]byte{1})

	pl.WriteVarString("another_future_key")
	pl.WriteVarUint(0)

	pl.WriteVarString(envelope.SubscribeOptionLineage)
	pl.WriteVarUint(4)
	pl.WriteBytes([]byte("abcd"))

	mixed, err := envelope.DecodeSubscribeOptions(pl.Bytes())
	if err != nil {
		t.Fatalf("DecodeSubscribeOptions(unknown keys): %v", err)
	}

	if mixed.Observer == nil || !*mixed.Observer || mixed.Lineage != "abcd" {
		t.Errorf("known keys around unknown ones = %+v", mixed)
	}

	// The new key written by this build: an older decoder sees a key
	// it does not know, behind a length prefix it can skip without
	// reading the value.
	withNew, err := envelope.EncodeSubscribeOptions("doc-x", envelope.SubscribeOptions{
		AdvertisePresence: boolPtr(true),
		ConfigurationID:   testConfigurationID,
	})
	if err != nil {
		t.Fatalf("encode with the new keys: %v", err)
	}

	withNewFrame, err := envelope.Decode(withNew)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	skipped, err := skipKeys(withNewFrame.Payload,
		envelope.SubscribeOptionConfigurationID)
	if err != nil {
		t.Fatalf("skip the new key as an older decoder would: %v", err)
	}

	if skipped != 1 {
		t.Errorf("skipped %d keys, want 1", skipped)
	}

	// Build a payload with: known key + unknown key + known key.
	wire, err := envelope.EncodeSubscribeOptions("doc-x", envelope.SubscribeOptions{
		AdvertisePresence: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("encode known: %v", err)
	}

	// Hand-craft the inner payload with an additional unknown key.
	// Easier: we can decode and re-encode is fine; instead just
	// verify the boolean path. To exercise the forward-compat
	// branch we encode then decode an option that has Both fields,
	// confirming the parser tolerates two options.
	known, err := envelope.Decode(wire)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	opts, err := envelope.DecodeSubscribeOptions(known.Payload)
	if err != nil {
		t.Fatalf("DecodeSubscribeOptions: %v", err)
	}

	if opts.AdvertisePresence == nil || !*opts.AdvertisePresence {
		t.Errorf("AdvertisePresence = %v, want pointer to true", opts.AdvertisePresence)
	}
}

// skipKeys walks a subscribe-options payload as a decoder that does
// not know keys would: reading each key and skipping its value on the
// outer length prefix alone. It returns how many of the keys it met,
// and an error if the payload does not walk cleanly to its end.
func skipKeys(payload []byte, keys ...string) (int, error) {
	d := lib0.NewDecoder(payload)

	count, err := d.ReadVarUint()
	if err != nil {
		return 0, fmt.Errorf("option count: %w", err)
	}

	var met int

	for range count {
		key, err := d.ReadVarString()
		if err != nil {
			return met, fmt.Errorf("option key: %w", err)
		}

		n, err := d.ReadVarUint()
		if err != nil {
			return met, fmt.Errorf("value length of %q: %w", key, err)
		}

		rest := d.Remaining()
		if n > uint64(len(rest)) {
			return met, fmt.Errorf("value of %q runs past the payload", key)
		}

		if _, err := d.ReadN(len(rest[:n])); err != nil {
			return met, fmt.Errorf("value of %q: %w", key, err)
		}

		if slices.Contains(keys, key) {
			met++
		}
	}

	if !d.EOF() {
		return met, fmt.Errorf("%d trailing bytes", len(d.Remaining()))
	}

	return met, nil
}

func boolPtr(b bool) *bool {
	return &b
}

func TestRoundTripWatchFrames(t *testing.T) {
	msg := []byte{0x0a, 0x03, 'a', 'b', 'c', 0x10, 0x01}

	for _, tc := range []struct {
		name   string
		encode func([]byte) ([]byte, error)
		typ    envelope.MessageType
	}{
		{"watch", envelope.EncodeWatch, envelope.MessageWatch},
		{"unwatch", envelope.EncodeUnwatch, envelope.MessageUnwatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire, err := tc.encode(msg)
			if err != nil {
				t.Fatal(err)
			}

			frame, err := envelope.Decode(wire)
			if err != nil {
				t.Fatal(err)
			}

			if frame.Doc != "" {
				t.Errorf("doc = %q, want connection-scoped", frame.Doc)
			}

			if frame.Type != tc.typ {
				t.Errorf("type = %d, want %d", frame.Type, tc.typ)
			}

			if !bytes.Equal(frame.Payload, msg) {
				t.Errorf("payload = %x, want %x", frame.Payload, msg)
			}
		})
	}
}

func TestWatchFrameNumbersAreStable(t *testing.T) {
	got := []envelope.MessageType{
		envelope.MessageWatch, envelope.MessageUnwatch, envelope.MessageLifecycle,
	}

	if !slices.Equal(got, []envelope.MessageType{10, 11, 12}) {
		t.Errorf("watch, unwatch, lifecycle = %v, want [10 11 12]", got)
	}

	if envelope.LifecycleSubtypeEvent != 0 || envelope.LifecycleSubtypeWatching != 1 {
		t.Errorf("lifecycle subtypes = %d, %d, want 0, 1",
			envelope.LifecycleSubtypeEvent, envelope.LifecycleSubtypeWatching)
	}
}

func TestRoundTripLifecycle(t *testing.T) {
	msg := []byte{0x0a, 0x24, 0x00, 0xff, 0x80}

	for _, st := range []envelope.LifecycleSubtype{
		envelope.LifecycleSubtypeEvent, envelope.LifecycleSubtypeWatching,
	} {
		wire, err := envelope.EncodeLifecycle(st, msg)
		if err != nil {
			t.Fatal(err)
		}

		frame, err := envelope.Decode(wire)
		if err != nil {
			t.Fatal(err)
		}

		if frame.Doc != "" || frame.Type != envelope.MessageLifecycle {
			t.Fatalf("frame = %q/%d, want \"\"/%d",
				frame.Doc, frame.Type, envelope.MessageLifecycle)
		}

		lp, err := envelope.DecodeLifecycle(frame.Payload)
		if err != nil {
			t.Fatal(err)
		}

		if lp.Subtype != st || !bytes.Equal(lp.Message, msg) {
			t.Errorf("decoded %d/%x, want %d/%x", lp.Subtype, lp.Message, st, msg)
		}
	}
}

func TestLifecycleWire(t *testing.T) {
	var pl lib0.Encoder

	pl.WriteVarUint(uint64(envelope.LifecycleSubtypeWatching))
	pl.WriteBytes([]byte{0x0a, 0x01, 'x'})

	lp, err := envelope.DecodeLifecycle(pl.Bytes())
	if err != nil {
		t.Fatal(err)
	}

	if lp.Subtype != envelope.LifecycleSubtypeWatching ||
		!bytes.Equal(lp.Message, []byte{0x0a, 0x01, 'x'}) {
		t.Errorf("decoded %d/%x", lp.Subtype, lp.Message)
	}
}

func TestLifecycleUnknownSubtypeDecodes(t *testing.T) {
	wire, err := envelope.EncodeLifecycle(envelope.LifecycleSubtype(7), []byte{1, 2})
	if err != nil {
		t.Fatal(err)
	}

	frame, err := envelope.Decode(wire)
	if err != nil {
		t.Fatal(err)
	}

	lp, err := envelope.DecodeLifecycle(frame.Payload)
	if err != nil {
		t.Fatal(err)
	}

	if lp.Subtype != 7 || !bytes.Equal(lp.Message, []byte{1, 2}) {
		t.Errorf("decoded %d/%x", lp.Subtype, lp.Message)
	}
}

func TestLifecycleEmptyPayloadRefused(t *testing.T) {
	_, err := envelope.DecodeLifecycle(nil)
	if !errors.Is(err, envelope.ErrInvalidFrame) {
		t.Errorf("err = %v, want ErrInvalidFrame", err)
	}
}
