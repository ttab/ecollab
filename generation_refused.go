package ecollab

import (
	"encoding/json"
	"fmt"
)

// GenerationZeroConfigurationID is the reserved configuration id that
// names generation 0, the RegisterMirror modules, to the service's
// DescribeMirror and StageBlocks. A subscription whose
// [Subscription.Configuration] reports an empty id is in generation 0 and
// passes this to them, since an empty id there names the current
// generation. It is not declared on a subscribe: declaring nothing is how
// a subscribe declares generation 0.
const GenerationZeroConfigurationID = "generation-0"

// GenerationRefusedReason says why a CloseReasonGenerationRefused
// close refused a subscribe at the generation gate, and with it what
// the client does next.
//
// The set may grow: a reason this library does not know decodes as
// itself, never as an error. A client that does not know a reason
// cannot tell whether a reload would help, so it reads the document
// rather than editing it and tells the person to reload.
type GenerationRefusedReason string

const (
	// GenerationRefusedUnknown: the declared configuration is not
	// registered with the service. For a page on a generation this
	// should not happen, since the environment service registers a
	// configuration before its revision is current: reload once, and
	// report it if it persists. For a client running an exclusive
	// configuration it is transient, as its registration may be on its
	// way: retry on a backoff.
	GenerationRefusedUnknown GenerationRefusedReason = "unknown"

	// GenerationRefusedRetired: the declared configuration is a
	// generation below the minimum, which may no longer start or join
	// a session. Reload once the source of the configuration serves at
	// least Required.
	GenerationRefusedRetired GenerationRefusedReason = "retired"

	// GenerationRefusedBelowDocument: the declared configuration is a
	// generation below the highest a session on the document has
	// reached, or below the open session's. Reload once the source of
	// the configuration serves at least Required.
	GenerationRefusedBelowDocument GenerationRefusedReason = "below_document"

	// GenerationRefusedOccupied: an exclusive session holds the
	// document and the client runs another configuration, or the
	// client runs an exclusive configuration and a session on a
	// generation holds the document. HeldBy names the session's
	// writers. A reload does not help: read the document, and
	// subscribe again once that session has ended.
	GenerationRefusedOccupied GenerationRefusedReason = "occupied"

	// GenerationRefusedOtherConfiguration: an observer of another
	// configuration than the open session's, which a reload cannot
	// fix: the observer is on a higher generation than the session,
	// or either of them is exclusive. Read the document, and subscribe
	// again once that session has ended.
	GenerationRefusedOtherConfiguration GenerationRefusedReason = "other_configuration"
)

// GenerationRefused is the message of a CloseReasonGenerationRefused
// close, encoded as JSON.
type GenerationRefused struct {
	// Reason is why the subscribe was refused.
	Reason GenerationRefusedReason `json:"reason"`

	// Declared is the configuration id the subscribe declared, empty
	// when it declared none (generation 0).
	Declared string `json:"declared"`

	// DeclaredGeneration is the declared configuration's rank: the
	// highest generation it is registered under. 0 when it is
	// exclusive, not registered, or generation 0.
	DeclaredGeneration int64 `json:"declared_generation"`

	// Required is the lowest generation the service would serve the
	// subscribe at: what the configuration a client reloads into must
	// be at least.
	Required int64 `json:"required"`

	// Current is the service's current generation, the highest
	// registered.
	Current int64 `json:"current"`

	// Minimum is the service's minimum generation, the lowest that
	// may start or join a session.
	Minimum int64 `json:"minimum"`

	// HeldBy is the subjects of the writers of the session that holds
	// the document, for GenerationRefusedOccupied only, so the person
	// can be told who has it. Left out for every other reason.
	HeldBy []string `json:"held_by,omitempty"`
}

// EncodeGenerationRefused encodes the message of a
// generation_refused close.
func EncodeGenerationRefused(m GenerationRefused) string {
	data, err := json.Marshal(m)
	if err != nil {
		// Strings and numbers cannot fail to marshal.
		panic(fmt.Sprintf("encode generation refused: %v", err))
	}

	return string(data)
}

// DecodeGenerationRefused decodes the message of a generation_refused
// close. A message that is not JSON is an error; a reason this
// library does not know decodes as itself, and fields it does not
// know are ignored.
func DecodeGenerationRefused(message string) (GenerationRefused, error) {
	var m GenerationRefused

	if err := json.Unmarshal([]byte(message), &m); err != nil {
		return GenerationRefused{}, fmt.Errorf("decode generation refused: %w", err)
	}

	return m, nil
}
