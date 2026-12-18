package ecollab

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// HandoverPostponedReason says why a handover could not complete, as
// a postponed GenerationHandover close and an
// EventGenerationHandoverPostponed event report it. It is for a log
// line or a person: what the client does is the same whatever the
// reason, so a reason this library does not know decodes as itself.
type HandoverPostponedReason string

const (
	// HandoverPostponedReflectFailed: reflecting the session under its
	// own configuration failed, or a sketch could not be
	// materialised.
	HandoverPostponedReflectFailed HandoverPostponedReason = "reflect_failed"

	// HandoverPostponedVersionRefused: the repository refused the
	// version the handover wrote.
	HandoverPostponedVersionRefused HandoverPostponedReason = "version_refused"

	// HandoverPostponedUnsupportedContract: the service cannot run the
	// session's configuration's module contract, as after a rollback
	// of the service.
	HandoverPostponedUnsupportedContract HandoverPostponedReason = "unsupported_contract"

	// HandoverPostponedModuleUnavailable: the session's
	// configuration's module bytes could not be read.
	HandoverPostponedModuleUnavailable HandoverPostponedReason = "module_unavailable"

	// HandoverPostponedRepositoryUnavailable: the repository could not
	// be reached.
	HandoverPostponedRepositoryUnavailable HandoverPostponedReason = "repository_unavailable"

	// HandoverPostponedNotBuilt: the service release does not run
	// handovers yet; the ordinary eviction ends the session.
	HandoverPostponedNotBuilt HandoverPostponedReason = "not_built"
)

// GenerationHandover is the message of a
// CloseReasonGenerationHandover close, encoded as JSON. It answers a
// read-write subscribe on a higher generation than the open
// session's: the session is being handed over, which ends it with a
// version written under its own configuration.
type GenerationHandover struct {
	// To is the generation the session is handed to.
	To int64 `json:"to"`

	// Since is when the first page asked for the handover.
	Since time.Time `json:"since"`

	// Postponed says the handover could not complete. The old
	// session's writers work on while they stay connected, and the
	// document stays read-only to newer clients until they leave.
	Postponed bool `json:"postponed"`

	// Reason is why the handover is postponed; empty when it is not.
	Reason HandoverPostponedReason `json:"reason"`
}

// EncodeGenerationHandover encodes the message of a
// generation_handover close.
func EncodeGenerationHandover(m GenerationHandover) string {
	data, err := json.Marshal(m)
	if err != nil {
		// A number, a time, a bool and a string cannot fail to
		// marshal.
		panic(fmt.Sprintf("encode generation handover: %v", err))
	}

	return string(data)
}

// DecodeGenerationHandover decodes the message of a
// generation_handover close. A message that is not JSON is an error;
// a postponement reason this library does not know decodes as
// itself.
func DecodeGenerationHandover(message string) (GenerationHandover, error) {
	var m GenerationHandover

	if err := json.Unmarshal([]byte(message), &m); err != nil {
		return GenerationHandover{}, fmt.Errorf("decode generation handover: %w", err)
	}

	return m, nil
}

// GenerationHandoverAnnounced is the data of an
// EventGenerationHandover event, which tells the clients of a session
// that a client on a higher generation is taking it over.
type GenerationHandoverAnnounced struct {
	// To is the generation the session is handed to.
	To int64 `json:"to"`

	// GateAt is when the service starts refusing updates with
	// UpdateRefusedHandoverInProgress: what a client holds is to be
	// sent before then.
	GateAt time.Time `json:"gate_at"`
}

// EncodeGenerationHandoverAnnounced encodes the data of an
// EventGenerationHandover event.
func EncodeGenerationHandoverAnnounced(m GenerationHandoverAnnounced) []byte {
	data, err := json.Marshal(m)
	if err != nil {
		// A number and a time cannot fail to marshal.
		panic(fmt.Sprintf("encode generation handover announcement: %v", err))
	}

	return data
}

// DecodeGenerationHandoverAnnounced decodes the data of an
// EventGenerationHandover event. Data that is not JSON is an error.
func DecodeGenerationHandoverAnnounced(data []byte) (GenerationHandoverAnnounced, error) {
	var m GenerationHandoverAnnounced

	if err := json.Unmarshal(data, &m); err != nil {
		return GenerationHandoverAnnounced{}, fmt.Errorf(
			"decode generation handover announcement: %w", err)
	}

	return m, nil
}

// GenerationHandoverPostponed is the data of an
// EventGenerationHandoverPostponed event: the handover could not
// complete, the update gate is lifted, and editing goes on.
type GenerationHandoverPostponed struct {
	// Reason is why the handover could not complete.
	Reason HandoverPostponedReason `json:"reason"`
}

// EncodeGenerationHandoverPostponed encodes the data of an
// EventGenerationHandoverPostponed event.
func EncodeGenerationHandoverPostponed(m GenerationHandoverPostponed) []byte {
	data, err := json.Marshal(m)
	if err != nil {
		// A string cannot fail to marshal.
		panic(fmt.Sprintf("encode generation handover postponed: %v", err))
	}

	return data
}

// DecodeGenerationHandoverPostponed decodes the data of an
// EventGenerationHandoverPostponed event. Data that is not JSON is an
// error, and so is data without a reason; a reason this library does
// not know decodes as itself.
func DecodeGenerationHandoverPostponed(data []byte) (GenerationHandoverPostponed, error) {
	var m GenerationHandoverPostponed

	if err := json.Unmarshal(data, &m); err != nil {
		return GenerationHandoverPostponed{}, fmt.Errorf(
			"decode generation handover postponed: %w", err)
	}

	if m.Reason == "" {
		return GenerationHandoverPostponed{}, errors.New(
			"decode generation handover postponed: no reason")
	}

	return m, nil
}
