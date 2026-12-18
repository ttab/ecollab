package ecollab

import (
	"encoding/json"
	"errors"
	"fmt"
)

// TerminateReason is why a session ended, as a session_terminated
// close reports it to the subscribers it was closed under, or, for
// TerminateReasonRebuilt, why a named document's generation did:
// that one is not a session ending, and the client must discard its
// copy rather than keep it.
//
// The set may grow: a client must treat a value it does not know as
// a session that ended for a reason it cannot act on, and subscribe
// again, except on a service-managed named document, where it
// discards its copy first as for a rebuild. A client built before a
// value existed keeps its copy, so a value that asks for the copy to
// be discarded is safe to send only to clients that know it.
type TerminateReason string

const (
	// TerminateReasonFrozen: the document was frozen, which is what
	// a publish does. Version is the frozen version and StateVector,
	// when present, its state: what the publish took.
	TerminateReasonFrozen TerminateReason = "frozen"

	// TerminateReasonEvicted: the session was evicted, the ordinary
	// end of a session nobody is editing any more. Its final version
	// and resume state have been written; the eviction is still
	// finishing, so a subscribe right away may be refused with
	// session_ending. Subscribing again within the resume window
	// continues the same lineage. StateVector, when present, is the
	// state the final version was written from.
	TerminateReasonEvicted TerminateReason = "evicted"

	// TerminateReasonSketchPromoted: the sketch was promoted to a
	// repository document, whose sessions begin a lineage of their
	// own. StateVector, when present, is the promoted sketch's.
	TerminateReasonSketchPromoted TerminateReason = "sketch_promoted"

	// TerminateReasonSketchDiscarded: the sketch was deleted with
	// DiscardSketch, and there is no document left to subscribe to.
	// The service never materialises a sketch it throws away, so
	// StateVector is absent: whatever the client holds that it did
	// not save elsewhere is the only copy, and a new sketch is the
	// only home for it.
	TerminateReasonSketchDiscarded TerminateReason = "sketch_discarded"

	// TerminateReasonLeaseLost: the service lost the repository lease
	// the session held to another holder, which owns the document
	// now. The lineage has ended and cannot be resumed — no resume
	// state was written, and the next subscribe begins a new one —
	// so the client's copy is to be compared against the repository
	// before any of it goes back in. StateVector is absent: the
	// service gave the session up without materialising it.
	TerminateReasonLeaseLost TerminateReason = "lease_lost"

	// TerminateReasonTailGap: the session goes on, but this
	// subscription fell so far behind it that the service had
	// already trimmed what it was about to be sent. Subscribe again
	// with the copy: the handshake hands over what it lacks, and the
	// copy's own unsent work goes back in with it, so nothing is
	// lost. SessionID is the session, still open; Version and
	// StateVector are absent, since nothing was materialised. A
	// client built before this value existed treats it as an unknown
	// reason, which asks for exactly that.
	TerminateReasonTailGap TerminateReason = "tail_gap"

	// TerminateReasonRebuilt: a service-managed named document —
	// today only __presence__ — was rebuilt into a new generation,
	// materialised afresh from the service's own records under a
	// fresh client id. The client's copy no longer shares ids with
	// it: discard the copy rather than merge it, and subscribe
	// again. The state then arrives on the update stream after
	// Synced, as a named document's always does. Version is zero,
	// SessionID empty, as a named document has no session, and
	// StateVector absent: the ended state of a copy the client
	// throws away is not worth comparing.
	TerminateReasonRebuilt TerminateReason = "rebuilt"

	// TerminateReasonSuperseded: the session was handed over to a
	// client on a higher generation (see
	// CloseReasonGenerationHandover). Its last version was written
	// under its own configuration, and its lineage has ended: the next
	// session starts a new one from that version, so the copy cannot
	// rejoin. Version is the version written, StateVector and
	// DeleteSet the state it was made from, and Generation the
	// generation the session was handed to. Settle the copy as after
	// a freeze: set aside what the ended state lacks. When no version
	// was written StateVector and DeleteSet are absent, and the whole
	// copy is set aside. Then take a configuration of at least
	// Generation before subscribing again: a subscribe on the old one
	// is refused generation_refused.
	TerminateReasonSuperseded TerminateReason = "superseded"

	// TerminateReasonExclusiveIdle: the session ran an exclusive
	// configuration, and its document had not changed for thirty
	// minutes. Version is its final version and StateVector and
	// DeleteSet the state it was made from; it is never resumed.
	// Settle the copy as after a freeze. Subscribing again starts a
	// new session from that version.
	TerminateReasonExclusiveIdle TerminateReason = "exclusive_idle"
)

// SessionTerminated is the message of a CloseReasonSessionTerminated
// close, encoded as JSON. It describes the state the session ended
// with, so a client can tell whether everything it sent made it in
// without reasoning about which of its updates the server saw.
type SessionTerminated struct {
	// Reason is why the session ended.
	Reason TerminateReason `json:"reason"`

	// Version is the repository version a freeze published, or the
	// final version a handover or an exclusive session's idle close
	// wrote. Zero for every other reason, and when the server has no
	// version for it.
	Version int64 `json:"version,omitempty"`

	// SessionID is the session that ended. Empty when the server did
	// not name it, and on a rebuild, as a named document has no
	// session.
	SessionID string `json:"session_id,omitempty"`

	// StateVector is the document's Yjs lib0 state vector as the
	// session ended with it: the frozen version's on a freeze, the
	// promoted sketch's on a promotion. Absent when the server did
	// not materialise the state, which a client reads as "unknown",
	// as on a sketch discard or a lost lease, and on a rebuild, whose
	// copy the client discards.
	// Compare the local document's vector against it. The structs in
	// Y.encodeStateAsUpdate(doc, StateVector) are exactly the inserts
	// the ended state lacks; its delete set is the local document's
	// whole delete set, so the update is never empty, and
	// Y.decodeUpdate(update).structs.length === 0 is the test for
	// "nothing missing". The comparison covers inserts, not
	// deletions; DeleteSet covers those. On the wire it is base64,
	// as encoding/json writes a []byte.
	StateVector []byte `json:"state_vector,omitempty"`

	// DeleteSet is a Yjs v1 update with no structs carrying the
	// document's whole delete set as the session ended with it, so
	// a client can tell a deletion the ended state lacks, which no
	// state vector shows. A client that deleted text the ended state
	// still holds finds a range of its own delete set outside this
	// one; LacksDeletions is the comparison. Absent whenever
	// StateVector is. Base64 on the wire, like StateVector.
	DeleteSet []byte `json:"delete_set,omitempty"`

	// Freeze says who froze the document and why, on a freeze. Nil
	// for every other reason, and for a freeze the server recorded
	// before it kept these.
	Freeze *Freeze `json:"freeze,omitempty"`

	// Generation is the generation the session was handed to, on
	// TerminateReasonSuperseded: the lowest the client's configuration
	// must be at before it subscribes again. Zero for every other
	// reason. It is a session generation, not the generation of a
	// named document that TerminateReasonRebuilt speaks of.
	Generation int64 `json:"generation,omitempty"`
}

// FrozenByAutoFreeze is Freeze.FrozenBy for a document the service
// froze itself when a subscribe found it in one of the workflow
// states the subscriber asked to have frozen, rather than a publish.
// Freeze.WorkflowState is then that state.
const FrozenByAutoFreeze = "system:auto-freeze-on-subscribe"

// Freeze is who froze a document and why.
type Freeze struct {
	// FrozenBy is the subject whose publish froze the document, or
	// FrozenByAutoFreeze.
	FrozenBy string `json:"frozen_by,omitempty"`

	// Statuses are the names of the statuses the publish set on the
	// frozen version, in the order it gave them, such as "usable" or
	// "withheld": what the publish was. Empty for an auto-freeze,
	// and for a publish that set none.
	Statuses []string `json:"statuses,omitempty"`

	// WorkflowState is the document's workflow state that made the
	// service freeze it, on an auto-freeze only.
	WorkflowState string `json:"workflow_state,omitempty"`
}

// ErrNoDeleteSet is LacksDeletions' answer for a message that carries
// no delete set: the server did not materialise the state, and
// whether a deletion made it in is unknown.
var ErrNoDeleteSet = errors.New("the session terminated message carries no delete set")

// LacksDeletions reports whether local deletes anything m's delete
// set does not: a deletion the client made that the ended state —
// the frozen version, on a freeze — does not hold. local is any Yjs
// v1 update carrying the client's whole delete set; the cheapest is
// one with no structs, doc.EncodeDiffV1(doc.StateVectorV1()) in
// goyjs, Y.encodeStateAsUpdate(doc, Y.encodeStateVector(doc)) in
// yjs. A message without a delete set answers ErrNoDeleteSet.
func (m SessionTerminated) LacksDeletions(local []byte) (bool, error) {
	if len(m.DeleteSet) == 0 {
		return false, ErrNoDeleteSet
	}

	_, ended, err := updateV1DeleteSet(m.DeleteSet)
	if err != nil {
		return false, fmt.Errorf("read the message's delete set: %w", err)
	}

	_, own, err := updateV1DeleteSet(local)
	if err != nil {
		return false, fmt.Errorf("read the local delete set: %w", err)
	}

	return !own.subtract(ended).empty(), nil
}

// EncodeSessionTerminated encodes the message of a
// session_terminated close.
func EncodeSessionTerminated(m SessionTerminated) string {
	data, err := json.Marshal(m)
	if err != nil {
		// Strings, a number and byte slices cannot fail to marshal.
		panic(fmt.Sprintf("encode session terminated: %v", err))
	}

	return string(data)
}

// DecodeSessionTerminated decodes the message of a session_terminated
// close. A message that is not JSON is an error — the close of a
// subscription the server reaped carries prose — and so is one
// without a reason.
func DecodeSessionTerminated(message string) (SessionTerminated, error) {
	var m SessionTerminated

	if err := json.Unmarshal([]byte(message), &m); err != nil {
		return SessionTerminated{}, fmt.Errorf("decode session terminated: %w", err)
	}

	if m.Reason == "" {
		return SessionTerminated{}, errors.New(
			"decode session terminated: no reason")
	}

	return m, nil
}

// Terminated reports the state a session ended with when err is, or
// wraps, a session_terminated close whose message decodes, or a
// subscribe_failed close whose message decodes: a subscribe refused
// because the document is frozen carries the freeze's
// SessionTerminated as its message. It is false for any other error,
// and for a close whose message is not a SessionTerminated, as the
// close of a reaped subscription and an ordinary subscribe failure
// are not:
//
//	if ended, ok := ecollab.Terminated(sub.Err()); ok {
//	    // Compare the local state vector against ended.StateVector,
//	    // and the local delete set with ended.LacksDeletions.
//	}
func Terminated(err error) (SessionTerminated, bool) {
	var closed *CloseError
	if !errors.As(err, &closed) {
		return SessionTerminated{}, false
	}

	if closed.Reason != CloseReasonSessionTerminated &&
		closed.Reason != CloseReasonSubscribeFailed {
		return SessionTerminated{}, false
	}

	m, decodeErr := DecodeSessionTerminated(closed.Message)
	if decodeErr != nil {
		return SessionTerminated{}, false
	}

	return m, true
}
