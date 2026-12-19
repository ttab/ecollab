# ecollab

The data library for the Elephant collaborative editing backend:
everything a program needs to work with a collaborative document
without being the service that hosts it.

It depends on [goyjs][goyjs] and [elephant-api][api], plus
[connect-go][connect] for the generated client the `Collaborate`
client drives, and nothing else. goyjs runs yrs as WebAssembly under
wazero, so this library is pure Go to its consumers: no cgo, no C
toolchain, `go build` cross-compiles it like anything else.

[connect]: https://connectrpc.com/docs/go/getting-started

[goyjs]: https://github.com/ttab/goyjs
[api]: https://github.com/ttab/elephant-api

## Status

Early. The version is `v0.x` and the Go API may still change. The
formats described here cannot change independently of the service that
speaks them, so they move at its pace rather than this library's.

What is here: the tree contract between a Y.Doc and a NewsDoc, the
reach into the application-private state a person's editor works in,
the decoding of the carets an editor publishes into awareness, the
presence schema, the named-document grammar, the protocol vocabulary,
the WebSocket and archive wire codecs, and the `Collaborate` client.
The client is exercised against a running server by the service's own
integration tests.

## The tree contract

A collaborative session for a repository document holds a Y.Doc whose
tree mirrors a `newsdoc.Document`. This package owns that
correspondence in both directions:

```go
update, err := ecollab.BuildSeedUpdate(doc, ecollab.RootName, lineage)
// ... apply update, and every update the session produces after it ...
doc, err := ecollab.Materialize(yDoc, ecollab.RootName)
```

`BuildSeedUpdate` turns a NewsDoc into the Yjs V1 update that seeds a
fresh session. `Materialize` turns a Y.Doc back into a NewsDoc. They
are one package because they are one contract: a change to either is
a change to both, and they are round-trip tested together.

The root YMap is named by `RootName` (`"document"`), and
`CollabKey` (`"_collab"`) names the application-private key the
translation skips. The seed also writes a second root, the lineage,
which is not part of the NewsDoc; see
["The lineage root"](#the-lineage-root).

### Yjs structural conventions for NewsDoc

The Yjs representation of a NewsDoc document uses only three Yjs
primitives:

- **YMap** for `Document` and each `Block`, and for the `data` field
  on a Block.
- **YArray** for `content`, `meta`, and `links` (and the same fields
  nested inside Blocks).
- **String** for every value: scalar fields on Document and Block,
  and values inside `data` maps.

YText, YXmlFragment, YXmlElement, and other rich Yjs types **do not
appear** in the NewsDoc-translatable portion of the tree. Plain
strings carry NewsDoc text content. This keeps the materialization
mechanical, and keeps the Yjs binding's scope minimal — nothing in
this path ever needs to operate on rich Yjs types.

The rich values a person is actually typing into live under
`_collab`, beside this tree rather than in it. Reading and editing
them is a separate job with separate tools; see
["Editing what a person is editing"](#editing-what-a-person-is-editing).

### Translation rules

The translation is purely syntactic. It does not interpret document
content, does not run plugins, and does not extend its understanding
based on document type; the same code handles every document type the
platform supports.

For a Document YMap, copy each NewsDoc-defined field to the
corresponding `newsdoc.Document` field:

- Scalar string fields (`uuid`, `type`, `uri`, `url`, `title`,
  `language`) → corresponding string fields on the proto.
- `content`, `meta`, `links` YArrays → corresponding `repeated Block`
  fields, applying the Block translation rules to each element.

For a Block YMap, the same approach:

- Scalar string fields (`id`, `uuid`, `uri`, `url`, `type`, `title`,
  `rel`, `role`, `name`, `value`, `contenttype`, `sensitivity`) →
  corresponding string fields.
- `data` YMap (string-to-string) → `map<string,string>` field.
- `links`, `content`, `meta` YArrays → corresponding nested `repeated
  Block` fields, recursing.

Keys outside the table are dropped, and a value of the wrong Yjs kind
is skipped rather than fatal: materialization is best-effort over a
contract clients are expected to honour, and one misplaced value must
not cost a session its snapshot.

### The `_collab` key is skipped

Both Document and Block YMaps carry an additional `_collab` key
whose value is a YMap; `BuildSeedUpdate` writes it empty on the
document and on every block. The materialization **skips this key
entirely** — it does not appear in the produced `newsdoc.Document`.
This is non-negotiable: `_collab` is not part of the NewsDoc schema,
so leaking it through would cause `Documents.Validate` (and
subsequently `Documents.Update`) to reject the snapshot.

The `_collab` map is keyed by application or component ID (e.g.
`se.ecms.article-editor`), and each value is a YMap whose internal
structure is the application's own concern — typically containing
YText, YXmlFragment, or other rich Yjs types used to support
collaborative editing of values that the application will eventually
commit to "real" NewsDoc fields. Nothing here traverses into
`_collab` and nothing here has an opinion about what is inside.
Frontends are responsible for keeping the NewsDoc-shaped portion of
the tree consistent with whatever collaborative state they are
maintaining inside `_collab`.

This split keeps the collab backend neutral: applications can extend
the data model with whatever supporting state they need, and the
backend stays unchanged. New plugin types, new editor features, new
collaborative widgets — all of these can live entirely inside
`_collab` without requiring backend awareness.

### Lifecycle of `_collab` data

Within an active collaborative session, `_collab` data is part of the
Y.Doc like any other state: it flows through Redis streams, is
archived to S3 with the rest of the session's update log, and is
visible to all subscribers. When a session evicts (graceful or
freeze), the next session for the same doc starts from the
repository's stored NewsDoc, which has no `_collab` content.
The seed writes `_collab` as an empty YMap on the document and every
block, so the container always exists and clients never create it;
they create only their own application key under it. The reason is
isolation: clients can still race on an individual key such as
`_collab['se.ecms.article-editor']`, but they no longer race on the
container, so an application can only conflict with itself instead of
deleting every other application's state. A lineage seeded before
this change, or a resumed one that keeps its stored state, may lack
the key, so `Collab.EnsureField` still creates it when missing.

Two consequences worth being explicit about:

- `_collab` is **session-scoped from the user's perspective**. It
  exists during a session and is gone after. Frontends that need
  persistence for UI state across sessions should write to a
  user-scoped named document (`__user:{sub}:{name}`), not stuff it in
  `_collab`.
- The audit archive in S3 still captures `_collab` updates, since the
  audit log records every update applied to the Y.Doc regardless of
  which keys it touches. Forensics asking "what did the
  article-editor plugin store in `_collab` during this session" can
  be answered by replaying the archive — though no normal use case
  needs this.

### The lineage root

A seed is a new CRDT lineage. `BuildSeedUpdate` writes into a fresh
Y.Doc with a client ID of its own, so two seeds built from the same
NewsDoc carry different item IDs, and an update made against one
cannot be merged into the other without duplicating the document's
structure. Nothing in a Yjs update identifies the lineage it belongs
to, so the lineage is written into the document as content.

`BuildSeedUpdate` takes the lineage, a ULID its caller mints, and
writes it as a string under `LineageKey` (`"id"`) in a root YMap
named `LineageRootName` (`"lineage"`). That root sits beside
`document`, not inside it: `Materialize` walks only the root it is
given, so the lineage never reaches a NewsDoc, and a test holds it to
that.

The lineage changes only when the service seeds a fresh session.
A join replays the session's existing log, and a resume carries the
previous session's state forward, lineage root included, so neither
changes it. A client that keeps a document across a disconnect keeps
its lineage with it, which is what lets the service tell a returning
client of the same history from one whose history is gone.

**The lineage a client persists and declares comes from the server,
not from the document.** The service records each session's lineage
itself, reports it in the `Synced` message that ends every
subscribe, and checks a client's declared lineage against its own
record. A client stores that value beside its local copy and
declares it on its next subscribe. The value in the lineage root is
document content: any writer to the document can overwrite it with
an ordinary update, and nothing in the update says it did — a set on
an existing map key names its neighbour rather than its parent, so
the write cannot be picked out without the document it applies to.
A client that took its lineage from the document would declare
whatever the last writer put there, and every client that did so
would be refused with `lineage_mismatch` on its next resume.

The root is there for a program holding a Y.Doc and no `Synced`
message — reading an archived or exported session, say — to learn
which history the document was seeded as:

```go
lineage, ok := ecollab.Lineage(yDoc)
```

```js
const seededAs = doc.getMap("lineage").get("id")
```

Treat what it returns as a description, not as an identity to
declare.

## Editing what a person is editing

The NewsDoc-shaped tree is a snapshot of committed values. The values
a person has open in an editor are the rich ones under `_collab`, and
a program that means to edit alongside that person edits those. This
is what `Collab` reaches.

```go
collab := ecollab.CollabOn(yDoc.Map(ecollab.RootName))
```

`CollabOn` takes the map that owns the state — a document root YMap,
or a block YMap read out of one — and reads nothing; the maps it
names may all be absent. Under it the layout is three levels deep:

```text
document                 the root YMap, named RootName
  _collab                CollabKey, a YMap keyed by application ID
    se.ecms.editor       one YMap per application
      _hydrated          HydratedKey, the application's markers
      title              one rich value per editable field
      body
```

The accessors follow it: `Map` for the `_collab` map, `App` for one
application's map, `Field` for the value it holds for a field key,
`FieldNode` for the same value as a `goyjs.Node` — a handle that
addresses the value by identity and is what the goyjs write methods
take — and `Hydrated` for the application's own marker. Every read
takes a `goyjs.ReadTxn` and every write a `goyjs.WriteTxn`, so the
reach composes with whatever else is happening in the same
transaction. Nothing here interprets the values; what is under the
application's key is still the application's own concern.

A field is a `Y.XmlText` whose delta is a sequence of embedded
`Y.XmlText` blocks, each carrying its properties as node attributes
and its text runs, with their marks as format attributes, in its own
delta. goyjs reads that whole and writes it back; its README
documents the delta, the node handles and the write scope.

### Offsets are UTF-16 code units

Every index and length that reaches a rich value — a retain, a
delete, an insertion point, a format range — counts UTF-16 code
units, because that is what Yjs counts and what the editor on the
other end derived its own numbers in. An embedded block is one unit
and a character outside the Basic Multilingual Plane is two.
`goyjs.UTF16Len` measures a Go string in them. An index computed from
`len(s)` over a Go string is wrong from the first non-ASCII
character, which in Swedish copy is the first word.

### Editing is cheap, creating is not

Two participants editing one rich value is what Yjs is for, and it
costs nothing: read the field, take its node, write through it.

```go
err := yDoc.Write(func(w *goyjs.WriteTxn) error {
    body, ok := collab.FieldNode(w.ReadTxn(), appID, "body")
    if !ok {
        return errors.New("no body to edit")
    }

    body.ApplyDelta(w, delta)

    return nil
})
if errors.Is(err, goyjs.ErrStaleNode) {
    // The value is gone: read the field again and work on what is there.
}
```

Creating a field is the dangerous half, and the hazard is structural
rather than a bug anyone can fix. Yjs resolves two participants
setting the same map key to one winner; the loser's map is deleted
with everything under it, including text already typed into a rich
value it held. That applies to each of the three levels — two
concurrent creates of `_collab` itself lose one application's whole
state.

`EnsureField` makes the local half safe and says so about the rest:

```go
err := yDoc.Write(func(w *goyjs.WriteTxn) error {
    _, err := collab.EnsureField(w, appID, "body",
        goyjs.XMLTextValue(nil, seed))
    if err != nil {
        return fmt.Errorf("ensure body: %w", err)
    }

    return nil
})
```

The check and the create are one write scope, so no other goroutine
on this document can slip between them, and the subtree is written
whole, so a peer never observes the map without the field. What it
cannot prevent is a concurrent create by a **peer**. So:

- **Edit a field that exists** rather than creating one.
- **Create only what the authoring application has not.** `Hydrated`
  reports whether the application considers the field its own; a
  marked field is one to edit, never one to replace.
- **Where a create is unavoidable, do it once and early**, before
  anyone has typed into the field, so a lost create costs an empty
  value rather than a paragraph.

After a create that lost, the goyjs handles say so rather than
failing silently: a write through the node returns an error matching
`goyjs.ErrStaleNode`, and reading the field reports it absent. The
response to both is to read again and work on what is there.

A value on the path that is not a map — a `_collab` key holding a
string — is refused with `ErrCollabShape` and nothing is recorded in
the scope. It means some participant is writing a different structure
under the same keys, and overwriting it would destroy whatever that
is.

### Finding and replacing text

A program that edits by content rather than by offset — "replace
this phrase", "comment on these words" — has to turn the words into
UTF-16 offsets in the paragraph's delta, and the delta is not the
text: formatting splits it into runs wherever a mark starts or ends,
and an inline element such as a link is an embed, one unit wide, with
its words in its own delta. `FindText` does that search:

```go
runs := paragraph.Delta()

for _, m := range ecollab.FindText(runs, "dricksvattnet") {
    // m.Index and m.Length are UTF-16 units in the paragraph.
}
```

A match may span runs of different formatting, never an embed: a
phrase running into a link cannot be formatted or replaced as one
span of the paragraph, so it is not found. The comparison is exact.

`ReplaceText` turns a match into the delta that replaces it, for
`Node.ApplyDelta` on the same paragraph. The replacement is written
with the formatting of the first unit it replaces, explicitly, rather
than inheriting whatever is in force to its left. Read the runs, find
and apply in one write scope, so the offsets are true for the
document they are written to; across a pause, hold a range instead
(below).

### Reading where the other participants are

An editor built on `@slate-yjs/core` binds `withCursors` to the
`Y.XmlText` it is editing and publishes the caret into awareness as a
pair of relative positions against that value. `CursorReader` decodes
that, so a program can ask of a peer's awareness state which value
they are editing and where in it:

```go
cursors, err := ecollab.NewCursorReader().Cursors(awareness)
if err != nil {
    log.Printf("some carets could not be read: %v", err) // and go on with the rest
}

for _, c := range cursors {
    resolved, err := c.Resolve(yDoc, read)
    if errors.Is(err, goyjs.ErrStaleNode) {
        continue // both values that peer's selection was in are gone
    }
    if err != nil {
        return fmt.Errorf("resolve a caret: %w", err)
    }

    for _, end := range resolved.Ends() {
        if collab.Editing(read, appID, "body", end) {
            // This peer has the caret in the body of this block.
        }
    }
}
```

`Cursors` reads every participant but the local client, ordered by
client ID, and leaves out the ones with no selection — a `null`
selection field is a participant who is present and not in a text. It
returns every caret it could read together with an error joining the
states it could not — one that is not a JSON object, an envelope with
no anchor and focus pair — so one foreign or broken peer costs a
program that peer's caret, not the room: act on the carets, log the
error, which names each client it could not read.

`Resolve` resolves the two ends on their own. A selection can run from
a paragraph into one a peer has since deleted; the end that is still
there is returned, the end that is gone is the zero `goyjs.Resolved`
with `AnchorGone` or `FocusGone` set, and `Ends` is the ends that
resolved, which is what to ask `Editing` about. Both ends gone is
`goyjs.ErrStaleNode`; an end the document has not received yet is
`goyjs.ErrPositionUnseen`, whichever the other end did.

The envelope is the application's choice, so it is the reader's to be
told. `WithCursorField` and `WithCursorDataField` name the two state
fields; they default to `DefaultCursorField` (`selection`) and
`DefaultCursorDataField` (`data`), which are `withCursors`'
`cursorStateField` and `cursorDataField` defaults in `@slate-yjs/core`.
A reader told the wrong name does not fail — a state without the field
is a participant with no selection — so the defaults are held to the
library itself: `cursor_slate_test.go` drives a real `@slate-yjs/core`
editor, at the release pinned in `testdata/node/package-lock.json`,
and reads what it publishes with the default reader. `Cursor.Data` is
whatever the editor publishes beside the caret — a display name, a
colour — left as JSON because its shape is the editor's too. The pair
inside the envelope is `anchor` and `focus`, which is `goyjs.Range`'s
spelling; an editor that wraps its positions some other way is decoded
by unmarshalling the state into your own type and letting
`goyjs.Position` decode each end. The library stops at the position,
and this package is only the common envelope around it.

One detail of the library worth knowing when reading its carets: a
caret at the end of a text run is anchored `AssocBefore`, to the last
unit of the run rather than to what follows, so it resolves to the end
of the run and stays there while a peer appends after it. Everywhere
else the caret is `AssocAfter`, yjs's default.

`Editing` is the question asked per block: does this end of the caret
point into the value that application holds for that field here, or
into anything nested inside it. The nesting is the whole question. A
field is a `Y.XmlText` of embedded paragraph blocks, and a caret
resolves into the innermost type it lies in — the paragraph, or an
inline node inside the paragraph — so the resolved `Node` is never the
field's, and `Editing` asks `goyjs.Value.Holds` of the field's value
rather than `Node.Same` of its node. It is false for a value of
another application, for a field the owner does not have, and for a
position that landed anywhere outside the field.

An editor bound to one field publishes both ends of a selection
against that field, so a selection is inside one value whichever
paragraphs it spans, and either end marks the field as busy. A
program that works below the field — leaving alone the paragraphs a
selection covers rather than the field — finds them as the embeds
between the block holding one end and the block holding the other in
the field's delta; `Editing` does not do that walk.

### Holding a place while you think

An offset is true only for the document it was computed from. A
program that reads a block, spends a second deciding, and then writes
at the offset it found writes in the wrong place if anyone typed
before that point meanwhile — silently, and the more often the longer
it thinks. A `goyjs.Range` names a run by the identity of the text
in it, so it is still the same run afterwards:

```go
// While reading: turn the offset into a range immediately, against
// the document the offset was computed from.
held, err := body.Range(read, offset, goyjs.UTF16Len(phrase))

// Later, in the write scope, against whatever the document has become.
resolved, err := yDoc.ResolveRange(w.ReadTxn(), held)
start, length, ok := resolved.Span()
```

What holding a range does not promise:

- **It is a place, not a lock and not a claim on the words.** What
  lies between the ends may have been rewritten while both ends still
  resolve, so an annotation lands on the place the program chose, not
  necessarily on the text it read. A `length` of 0 means the run was
  deleted and there is nothing left to annotate.
- **The value can be gone.** A block deleted, a field replaced by a
  create that won: resolution reports `goyjs.ErrStaleNode`, which is
  an ordinary outcome of concurrent editing. Read the parent again and
  decide again.
- **`ok == false` from `Span` means the ends are in different
  values.** A range taken with `Node.Range` always has both ends in
  one value; a caret read out of awareness need not, because a person
  can select across blocks.
- **A peer can be ahead.** `goyjs.ErrPositionUnseen` says the position
  names content this document has not received yet; sync and resolve
  again rather than discarding it.
- **Awareness is a snapshot, a range is not.** Knowing which blocks
  the peers were in when you looked says nothing about where they will
  type next — which is exactly why the range, and not the reading of
  awareness, is what makes a deferred write land correctly.

`example_agent_test.go` is all of this in one file: an agent reads the
peers' carets, leaves the block a human is in alone, holds a range
over the run it decided to comment on, and attaches the comment after
a colleague has typed at the start of that block. It is meant to be
read and copied.

## The presence document

`__presence__` is a single service-managed named document carrying
who is subscribed to what, tenant-wide. The collab service is its
only writer; any authenticated caller may subscribe to it read-only.
`ecollab/presence` owns its schema:

```go
entries := presence.Read(yDoc)          // by doc id, then subscription id
who := presence.ReadDoc(yDoc, docID)    // one document's participants
```

- The document id is `presence.DocID` (`__presence__`).
- The state lives under the YMap root `presence.RootName`
  (`by_doc`) — deliberately not the `RootName` a repository document
  uses.
- The root is keyed by **doc id**. Each value is a nested YMap keyed
  by **subscription id**, and each of those is a flat YMap carrying
  one `presence.Entry`: `subject`, `joined_at` (RFC3339Nano, UTC),
  `doc_kind`, and `identity` (the JSON form of `presence.Identity`).

Keying the outer map by doc id is what makes the document usable as
a live index: a client rendering a document list binds reactively to
the value at one doc id and picks up that document's presence
changes without walking every participant in the tenant.

Reading is best-effort, as materialisation is: a field of the wrong
Yjs kind, an unparseable `joined_at` or an `identity` that is not the
JSON this package writes yields the zero value for that field. One
malformed entry does not cost a reader the document.

`Entry.Input()` is the other direction, and the service writes
through it — both on a join and when the presence reconciler rebuilds
an entry a lost write dropped, so a repaired entry reads exactly as
the join would have written it.

### The schema is a contract

Presence used to be an implementation detail of the service's
subscribe orchestrator. It is not one any more: with a reader here,
**changing an entry field is a change to this package first**, then
to the service, and only a version of each that agree will round-trip
an entry. Adding a field means adding it to `Entry` and to both its
encoder and its reader in one commit; renaming or removing one is a
breaking change to every consumer reading the document.

Two things are deliberately *not* here, because they are the
service's and not the schema's: which doc kinds write presence at all
(the service's `sub.DocKindWritesPresence` is the single answer), and
every mutation — replaying the presence stream, rewriting a per-doc
inner map whole, pruning against the subscription table. Presence
mutations replay the whole stream, so the service batches them; a
reader never needs to know that.

## Named documents

A named document is a Yjs document the collab service hosts itself,
not a mirror of a repository document, and it is addressed by a
reserved `__`-prefixed id rather than a UUID. `ecollab/named` is the
grammar:

```go
doc, err := named.Classify(docID)        // kind, and the parsed parts
id := named.FormatUserDocID(sub, "bookmarks")
state, err := named.WalkToJSON(yDoc, doc.RootName())
```

Two kinds exist:

- **`__presence__`** — the service-managed presence document above.
  `named.KindService`, any authenticated caller may subscribe,
  read-only, and its state lives under `presence.RootName`.
- **`__user:{url-encoded sub}:{name}`** — one person's own
  observable state: bookmarks, recents, UI preferences.
  `named.KindUser`, read-write to the owner and to nobody else, under
  the conventional `ecollab.RootName`.

Anything else `__`-prefixed is `ErrUnknownNamedDoc`, and a
recognized kind that will not parse is `ErrMalformedNamedDoc`: the
`__` prefix is reserved, so a client cannot conjure a named document
by picking a new name for one. An id without the prefix classifies
as `named.KindRepository` and is not parsed further, which is what
lets a caller run `Classify` on every id it handles and branch on
the kind.

`FormatUserDocID` is the only writer of the user-scoped form. The
owner's subject is URL-encoded, so a hand-built id that encodes it
differently is a different document — the round trip through
`Classify` is the definition.

`Doc.RootName()` answers which YMap root the document's state lives
under, and going through it is what keeps a writer, a reader and the
service's inspection on the same root.

### Subscribing to a named document

A named document has no session and no repository version, but its
`Synced` still names a lineage: the history the client's copy may be
merged into.

- For `__presence__` it is the document's **generation**. The
  service rebuilds presence into a new generation under fresh client
  ids, so a copy of another generation shares nothing with it. Its
  state arrives on the update stream after `Synced`, and a socket
  that is up during a rebuild is told with a `session_terminated`
  close carrying `rebuilt`.
- For a user-scoped document it is the **stored lineage**, minted
  when the document is first subscribed and kept beside its state.
  A user-scoped subscribe is a two-way handshake like a repository
  document's: the service sends a Step 1 with its own state vector,
  which the client answers with a Step 2 carrying what it holds that
  the service lacks, and the catch-up for the client — what changed
  since the state vector its subscribe carried — arrives as an
  ordinary update after `Synced`, not as a Step 2 before it.

**A named document is never refused on its declared lineage.** A
subscribe declaring a lineage other than the current one proceeds:
the service sends the whole state after a `Synced` naming the current
lineage, and the client, comparing that with the lineage it holds,
discards its copy on a difference rather than merging it. A client
that declares nothing joins and is caught up from its state vector.
No `lineage_mismatch` close is ever sent for a named document, and a
user-scoped document never gets `rebuilt`.

### Allowed Yjs types in named documents

Named documents are *conventionally* restricted to **YMap, YArray,
and string** — the same type set as the NewsDoc-translatable portion
of repository docs. The use cases for named docs are observable state
(presence, bookmarks, recents, UI preferences), where rich
collaborative-text types aren't needed. If a future use case
genuinely requires collaborative text editing in a named-doc context,
it should go through the normal repository-doc + `_collab`
mechanism, not extend the named-doc type set.

This is a *convention*, not an enforced contract. The transport,
persistence, and convergence layers are all type-agnostic: the
service appends opaque update bytes, the snapshotter re-encodes via
`EncodeStateV2`, and clients apply opaque updates — none inspect Yjs
types. The only place a named doc's content is walked by type is
`WalkToJSON`, which the service's `InspectNamedDocument` serves from.
Rather than enforce the convention on the hot write path (which would
add a rebuild to every write purely to guard a support endpoint), the
walk renders any rich type that does land in a named doc
**best-effort**: YText/YXmlText become their plain string,
YXmlElement its serialized XML, binary base64, and the
non-stringable shared types (fragment, subdoc, weak) plus any unknown
kind a `{"_yjs": "..."}` marker. Inspection therefore never fails on
unexpected content.

### Walking a document with rich text

The string rendering is lossy, and on a repository document's
`_collab` state it loses everything: an editor stores a field as a
YXmlText whose content is embedded block YXmlTexts, so the field has
no text of its own and renders as `""`. `named.WithStructuredText()`
renders the rich types as their structure instead, and it is what the
service's `InspectDocument` uses:

```go
state, err := named.WalkToJSON(yDoc, ecollab.RootName,
	named.WithStructuredText())
```

A YText or YXmlText becomes `{"_yjs": "text" | "xmltext",
"attributes": {...}, "delta": [...]}`, each delta op an
`{"insert": "..."}` or an `{"embed": ...}` with its format
`attributes`, and an embedded block is walked the same way. A
YXmlElement becomes `{"_yjs": "xmlelement", "tag", "attributes",
"children"}` and a YXmlFragment `{"_yjs": "fragment", "children"}`.
Empty attribute maps are left out. Every other kind renders as
before.

## The protocol vocabulary

The strings a participant and the service exchange about a session,
as opposed to the document's contents. They are here because a
client has to act on them, and acting on them means agreeing with
the service about what each one is.

### Encoding tags

`ecollab.Encoding` tags what one entry in a document's update log
carries. The tag travels with the entry wherever the entry goes — a
live subscription, the S3 archive, and `SessionUpdateRecord.encoding`
on the archive-reading RPCs — so a program replaying a session sees
the same vocabulary the live pipeline used:

| Tag | Carries |
| --- | --- |
| `v1`, `v2` | Yjs document updates. Apply in stream order. |
| `v1-seed`, `v2-seed` | Yjs updates the emitter called structural seeding rather than authorship. Apply them exactly as `v1` and `v2` — the tag is for attribution, not for filtering. |
| `v1-resync` | A Yjs v1 update that arrived in a client's sync step 2 while its subscription was opening: edits the client made while it was away. Byte-identical to `v1`, applied and attributed like it. The service stamps it from where the update arrived; a client never claims it. |
| `aw` | An awareness update. Not document state; never apply it to a Y.Doc. |
| `evict` | The session ended. The payload is the JSON `ecollab.SessionTerminated`, and a live subscriber sees it as a `Close` with reason `session_terminated` carrying it as the message; see [Close reasons](#close-reasons). |
| `stateless` | A server-issued lifecycle event, `{"event": ..., "data": ...}`. |
| `step2` | The catch-up diff for one subscriber. Addressed to a subscriber rather than to the document, so it is never persisted and never appears in the archive. |

The set is closed and the values are durable: a record written years
ago still carries one of these strings, so a value can be added but
never repurposed.

### Subscription mode

`ecollab.SubscriptionMode` is the read/write capability the service
granted a subscription, decided once when it opens and carried on
the `Synced` message that ends initial state transfer. Believe it:
an update sent on a `read_only` subscription is refused and closes
that subscription rather than being ignored.

### Events

A server-issued lifecycle event scoped to one document arrives as an
`Event` — a `stateless` frame on the WebSocket — with a name and a
JSON payload. The names are `ecollab.Event*`; a name that is not
among them is newer than the client and is ignored rather than
guessed at.

| Event | Means | Data |
| --- | --- | --- |
| `publish_in_progress` | A publish has soft-stopped the session: updates are paused until it clears, awareness is not. | `initiated_by`, `expires_at` |
| `publish_cleared` | The soft-stop is over, because the publish finished or expired. Updates flow again. | `by`, `reason` |
| `session_reset` | An operator discarded the session's collaborative state; everything the subscription holds locally is gone from the session. | `by`, `reason`, `session_id` |
| `update_refused` | The service did not forward an update or a sync step 2 the connection sent for the document, so that work is not in the session. | `reason` |
| `generation_handover` | A client on a higher generation is taking the session over; updates are refused from `gate_at`, so send what you hold before then. | `to`, `gate_at` |
| `generation_handover_postponed` | The handover could not complete: the update gate is lifted and editing goes on. | `reason` |

`update_refused` is sent ahead of the `Synced` answering the
client's next sync check, so a `Synced` still proves that every frame
before it was taken. Its `reason`, `ecollab.UpdateRefused*`, says
what to do with the work, which is still in the client's copy:

```json
{"reason": "unavailable"}
```

- `unavailable` — the service could not take it: a read it gates
  updates on, or the append to the session's stream, failed. Keep the
  work and hand it over again with a fresh handshake.
- `not_subscribed` — the connection holds no subscription for the
  document: the update came after the client's own unsubscribe, or
  after the service ended the subscription and before its `Close`
  arrived. Keep the work, but do not re-handshake on this alone; the
  `Close` that follows, or the client's own next subscribe, decides
  what happens to the document.
- `publish_in_progress` — refused under a publish soft-stop. It comes
  *in addition to* the `publish_in_progress` announcement, which keeps
  its shape, so a client can tell its own refused update from the
  announcement of a publish. Send the work again after
  `publish_cleared`.
- `rate_limited` — the document's session holds more than the service
  will keep for one document, and its updates are paused until the
  service catches up. It is per document, not the connection-wide
  `rate_limited` close, and nothing is closed. Keep the work and hand
  it over again with a later handshake, as for `unavailable`.
  Awareness for the document is dropped while the pause lasts, not
  refused.
- `handover_in_progress` — refused under a handover's update gate
  (see [Generations and handovers](#generations-and-handovers)). Keep
  the work: send it again after `generation_handover_postponed`, or,
  when the session ends `superseded` instead, settle it against that
  end like any work the last version lacks.

A reason the client does not know is treated as `unavailable`.
Read-only, frozen and reaped subscriptions are not answered this
way: they keep their `Close`. Awareness is never refused with it.
`DecodeUpdateRefused` reads the payload.

`generation_handover`'s data is `ecollab.GenerationHandoverAnnounced`,
`DecodeGenerationHandoverAnnounced` reads it, and a retry of a
postponed handover announces it again:

```json
{"to": 9, "gate_at": "2026-12-18T09:30:02Z"}
```

`generation_handover_postponed`'s is
`ecollab.GenerationHandoverPostponed`, read by
`DecodeGenerationHandoverPostponed`, with the reasons of a postponed
handover close below:

```json
{"reason": "reflect_failed"}
```

### Close reasons

A subscription the server closes on its own carries one of
`ecollab.CloseReason*` as the reason on the `Close` message, and a
connection it refuses carries one on the terminal error — in the
`reason` metadata on the Connect stream, or in the close frame on
the WebSocket transport. The reason, not the code, is what says what
to do about it: `no_active_session` means read the repository
version instead, `session_terminated` means subscribe again for a
fresh session — throwing the copy away first when its `reason` is
`rebuilt` — `session_ending` means that session's eviction is
still finishing — keep the document and its lineage and subscribe
again after a short wait, `token_expired` means re-authorize, `rate_limited`
means coalesce rather than reconnect, `lineage_mismatch` means the
client's copy belongs to a history the session no longer has — keep
it, recover what is worth keeping, and subscribe again from empty —
`generation_refused` means the configuration the client declared may
not join the document now — what to do depends on its `reason` — and
`generation_handover` means the subscribe is handing the document's
session over to the client's configuration — read the document and
subscribe again once the session has ended. `subscribe_failed` is
retryable after a backoff, and is also what a subscribe gets when the
service cannot read its registered configurations or cannot run the
declared one.

Four of the messages are structured, each a JSON object.
`session_terminated`'s says how the session ended and the state it
ended with, and `lineage_mismatch`'s says how the client's own
lineage ended; both carry a `reason` and a repository `version`.
`generation_refused`'s says why the declared configuration was refused
and which generations would be served, and `generation_handover`'s
which generation the session is handed to and whether the handover is
postponed. [Generations and handovers](#generations-and-handovers)
describes the last two, and what each kind of client does with them.

`session_terminated`'s message is `ecollab.SessionTerminated`: the
`reason` the session ended — `frozen` for a publish, `evicted`,
`sketch_promoted`, `sketch_discarded`, `lease_lost`, `tail_gap`,
`rebuilt`, `superseded` or `exclusive_idle` —
the repository `version` a freeze
published, or a handover or an idle close wrote (absent otherwise),
the `session_id` that ended,
the `state_vector` the session ended with, the Yjs lib0 state vector,
and its `delete_set`, a Yjs v1 update with no structs carrying the
ended state's whole delete set, both base64-encoded, and on a freeze
`freeze`, who froze the document and why:

```json
{"reason": "frozen", "version": 12, "session_id": "01K6HA2B7C9D3E5F8G0H1J4K6M", "state_vector": "AqTVgcwKOY2Iq7oEAw==", "delete_set": "AAEFAQAC", "freeze": {"frozen_by": "core://user/alice", "statuses": ["usable"]}}
```

`freeze.frozen_by` is the subject whose publish froze the document,
and `freeze.statuses` the names of the statuses that publish set on
the frozen version, such as `usable` or `withheld`, which is what
tells a publish from a withdrawal. A document the service froze
itself, because a subscribe found it in a workflow state the
subscriber asked to have frozen, has `frozen_by`
`system:auto-freeze-on-subscribe` (`ecollab.FrozenByAutoFreeze`),
no statuses, and that state as `freeze.workflow_state`. `freeze` is
absent on every other reason, and on a freeze recorded before the
service kept it.

On a freeze `state_vector` is the frozen version's, so it answers
what a writer most wants to know when a publish takes the document
from under it: did everything I typed make it in? Compare the local
document's vector against it. If the session's dominates, everything
the client made is in the version and there is nothing to keep.
Otherwise the structs in `Y.encodeStateAsUpdate(doc, state_vector)`
are exactly the inserts the version lacks, and that update, or the
whole copy, is what to recover. Its delete set is the copy's whole
delete set rather than only what the version lacks, so the update is
never empty: test `Y.decodeUpdate(update).structs.length === 0`, not
its length, for "nothing missing".
An absent `state_vector` means the server did not materialise the
state and the answer is unknown, so treat the copy as possibly
holding unsaved work. A state vector says nothing about what was
deleted, so deletions are compared against `delete_set`: a range of
the copy's own delete set outside it is a deletion the version does
not hold, and `SessionTerminated.LacksDeletions` makes that
comparison from the copy's delete set
(`Y.encodeStateAsUpdate(doc, Y.encodeStateVector(doc))`). Nothing
missing on both counts means there is nothing to keep. A subscribe
refused because the document is frozen is closed with
`subscribe_failed` and the freeze's `SessionTerminated` as its
message. A subscription the server reaped is closed with
`session_terminated` and a prose message rather than this object,
unless the document was frozen under it, when the message is the
freeze's. `EncodeSessionTerminated` and `DecodeSessionTerminated` are
the codec, and `ecollab.Terminated` finds a decoded one in a client
error, on either close reason.

`sketch_discarded` is a sketch deleted with `DiscardSketch`: there
is no document left to subscribe to. The service never materialises
a sketch it is throwing away, so the message carries no
`state_vector` or `delete_set`, and the client's copy is the only one
of whatever it holds:

```json
{"reason": "sketch_discarded", "session_id": "01K6HA2B7C9D3E5F8G0H1J4K6M"}
```

`lease_lost` is a session whose repository lease the service lost to
another holder, which owns the document now. The session's lineage
has ended and cannot be resumed — no resume state was written — so
subscribing again begins a new lineage, and the copy is to be
compared against the repository's current version before any of it
goes back in, as for a `lineage_mismatch`. The service gave the
session up without materialising it, so there is no `state_vector`
or `delete_set`:

```json
{"reason": "lease_lost", "session_id": "01K6HA2B7C9D3E5F8G0H1J4K6M"}
```

`tail_gap` is a subscription that fell so far behind its session
that the service had already trimmed what it was about to send it.
The session goes on; only the subscription has ended. Subscribe again
with the copy: the handshake hands over what the copy lacks and takes
in the copy's own unsent work, so nothing is lost. The message names
the session, which is still open, and carries no `version`,
`state_vector` or `delete_set`, since nothing was materialised:

```json
{"reason": "tail_gap", "session_id": "01K6HA2B7C9D3E5F8G0H1J4K6M"}
```

`rebuilt` is a service-managed named document — today only
`__presence__` — rebuilt into a new generation: the service
materialised a fresh document from its own records under a fresh
client id, and the copy the client holds no longer shares ids with
it. Discard the copy rather than merge it, and subscribe again; the
state then arrives on the update stream after `Synced`, as a named
document's always does, so there is no Step 2 to wait for. The
message carries no `version`, no `session_id` — a named document has
no session — and no `state_vector` or `delete_set`, since the ended
state of a copy the client throws away is not worth comparing:

```json
{"reason": "rebuilt"}
```

`superseded` is a session handed over to a client on a higher
generation: its last version was written under its own configuration,
its lineage has ended, and the next session starts a new one from that
version, so the copy cannot rejoin it. The message carries the
`version` written, the `state_vector` and `delete_set` it was made
from, and the `generation` the session was handed to. Settle the copy
as after a freeze — set aside what the ended state lacks — and take a
configuration of at least `generation` before subscribing again: one
on the old configuration is refused `generation_refused`. When no
version was written the message carries no state, and the whole copy
is set aside:

```json
{"reason": "superseded", "version": 14, "session_id": "01K6HA2B7C9D3E5F8G0H1J4K6M", "state_vector": "AqTVgcwKOY2Iq7oEAw==", "delete_set": "AAEFAQAC", "generation": 9}
```

`exclusive_idle` is a session on an exclusive configuration whose
document had not changed for thirty minutes. It carries the final
`version` and the state it was made from, settled as after a freeze;
it is never resumed, and subscribing again starts a new session from
that version:

```json
{"reason": "exclusive_idle", "version": 15, "session_id": "01K6HA2B7C9D3E5F8G0H1J4K6M", "state_vector": "AqTVgcwKOY2Iq7oEAw==", "delete_set": "AAEFAQAC"}
```

`rebuilt` is the one reason that is not a session ending, and the
one where subscribing again with the old copy is wrong: the stale
copy's entries survive the merge. A client treats a reason it does
not know as a session that ended and subscribes again, except on a
service-managed named document, where it discards its copy first as
for `rebuilt`. A client built before a reason existed keeps its copy,
so a reason that asks for the copy to be discarded is safe to send
only to clients that know it.

`lineage_mismatch`'s message is `ecollab.LineageMismatch`, holding
the session's current `lineage` — empty when no session was open and the subscribe would have seeded a
lineage the copy cannot belong to — the `reason` the copy's own
lineage ended with, and the repository `version` it ended at, so a
client can tell the person why their offline edits no longer apply and
compare the copy against the version it was last in step with:

```json
{"lineage": "01K6H9Z3QJ8M5V2X4N7P0R1S2T", "reason": "frozen", "version": 12}
```

| Reason | The copy's lineage ended because | The work |
| --- | --- | --- |
| `frozen` | the document was frozen, which a publish does; `version` is the frozen one | can go back in after the document is unfrozen, once compared against `version` |
| `reset` | someone deliberately reset the document's collaborative state | was set aside on purpose; offer it, don't restore it |
| `purged` | a session of the lineage was purged, normally on a legal request | holds content meant to go; keep it apart |
| `discarded` | the sketch was deleted with `DiscardSketch` | has no document to go back into; a new sketch is its only home |
| `promoted` | the sketch became a repository document; `version` is the one the promotion created | can be compared against that version and re-applied to the document |
| `expired` | nobody came back within the 24 hour resume window; the document itself did not change | can go back in, compared against `version` |
| `anchor_moved` | the document was written outside collaboration after the eviction, or deleted and recreated | predates the repository's current version; compare before re-applying |
| `lease_lost` | the service lost the session's repository lease to another holder, which owns the document now | predates whatever that holder wrote; compare against the repository's current version before re-applying |
| `superseded` | the session was handed over to a client on a higher generation; `version` is its last | set aside what it holds beyond `version` |
| `exclusive_closed` | the session ran an exclusive configuration, whose sessions are never resumed; `version` is its last | set aside what it holds beyond `version` |
| `unknown` | the server has no record of it; also the value for any reason a client does not know | is the client's to judge |

`version` is zero when the lineage knew no repository version, as a
sketch's does not.

`EncodeLineageMismatch` and `DecodeLineageMismatch` are the codec,
and the client hands the result over decoded.

`generation_refused`'s message is `ecollab.GenerationRefused`: the
`reason`, the configuration id the subscribe `declared` (empty for
generation 0), its rank as `declared_generation` (0 when it is
exclusive or not registered), the lowest generation that would be
served as `required`, the service's `current` and `minimum`
generations, and for `occupied` only, `held_by`, the subjects of the
writers of the session that holds the document:

```json
{"reason": "occupied", "declared": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08", "declared_generation": 9, "required": 9, "current": 9, "minimum": 7, "held_by": ["core://user/anna"]}
```

`generation_handover`'s is `ecollab.GenerationHandover`: the
generation the session is handed `to`, `since` when the first client
asked for it, and whether it is `postponed`, with the `reason` it could
not complete (`reflect_failed`, `version_refused`,
`unsupported_contract`, `module_unavailable`, `repository_unavailable`,
or `not_built` from a service that does not run handovers yet), empty
otherwise:

```json
{"to": 9, "since": "2026-12-18T09:30:00Z", "postponed": false, "reason": ""}
```

A reason a client does not know, in either, decodes as itself and is
never an error. `EncodeGenerationRefused`, `DecodeGenerationRefused`,
`EncodeGenerationHandover` and `DecodeGenerationHandover` are the
codecs, and the client hands both over decoded.

The constants are untyped, so they compare directly against the
wire's plain string.

### State vectors

`ecollab.StateVector` decodes the lib0 state vector goyjs produces
and the service echoes back in the `server_state_vector` metadata
when it refuses a snapshot as stale. `Dominates` answers the
question that refusal was about — has this participant seen
everything the server had — and `FirstShortfall` names a client it
is behind on. `DecodeStateVector` refuses a vector with more than
`MaxStateVectorEntries` entries rather than honouring a
caller-controlled allocation hint.

`ecollab/lib0` is the varint and varstring layer underneath, shared
with the WebSocket envelope and the archive's chunk records below.

## The Collaborate client

`ecollab.Client` is a live editing session from the outside: one
bidirectional stream carrying any number of document subscriptions,
each folding the session's updates into a Y.Doc of its own.

```go
c, err := ecollab.Dial(ctx, endpoint, ecollab.HTTP2Client(),
	ecollab.WithTokenSource(tokens))
if err != nil {
	return err
}
defer c.Close()

sub, err := c.Subscribe(ctx, docID, ecollab.Observer())
if err != nil {
	return err
}

doc, err := sub.NewsDoc() // Materialize, on demand
```

`Subscribe` returns once the server has finished initial state
transfer, so the document is readable with no further waiting: the
Step 2 diff against the state vector the subscribe carried has been
applied, and the granted `Mode` and the session's `Lineage` are
known. The transfer runs both ways — see
["Working offline"](#working-offline). `Update` mutates the local
document and forwards what the mutation produced; `Seed` is the same
thing tagged as structural seeding rather than authorship. `Read`
and `NewsDoc` are how the document is read — the stream's writer is
holding the same lock, so the Y.Doc itself never escapes.

### Working offline

A client that keeps a document across a disconnect — an agent that
works through a network blip, or one that is only connected some of
the time — persists two things: the document's state, and the
lineage `Subscription.Lineage` reported for it. Coming back, it
restores the state into a Y.Doc and subscribes with both:

```go
doc := goyjs.New()
err := doc.ApplyUpdateV2(saved.State)
// ...
sub, err := c.Subscribe(ctx, docID,
	ecollab.WithDoc(doc), ecollab.WithLineage(saved.Lineage))
```

The handshake delivers both backlogs. The server sends a Step 2 with
what changed while the client was away, then a Step 1 with its own
state vector; the client answers that with a Step 2 carrying what the
session lacks — the offline edits — and `Synced` ends it. The server
sends `Synced` without waiting for the client's Step 2, so when the
client did send one, `Subscribe` runs the handshake a second time
before it returns: the server handles a connection's messages in
order, and the second Step 1 shows whether the edits were taken.

So the server's backlog is in the document when `Subscribe` returns,
and the client's usually is in the session — but not always, and
**`WaitDelivered` is what says so.** It returns nil once nothing is
owed, waits while a publish soft-stop holds the edits back, and
returns `ErrResyncDropped` if the server dropped them without a
refusal, or an `*UpdateRefusedError` if it refused them. A client that means to discard its persisted copy, or to
`Close`, after resuming waits on it first; until then, keep the copy.

An answer with nothing the session lacks is not sent. That is not
the same as an empty diff: a Yjs diff carries the sender's whole
delete set whatever state vector it is computed to, so the client
sends one only when it has items the server lacks, or deletions
beyond those the server's Step 2 showed it already holds. A
read-only subscription is sent no Step 1 and answers nothing.
`ExampleClient_Subscribe_resume` is the whole shape.

The lineage persisted is always the one `Synced` reported, never the
value in the document's lineage root; see
["The lineage root"](#the-lineage-root) for why. `Resync` declares
the subscription's current lineage unless told otherwise.

Five things can stop the edits from going through:

- **A publish soft-stop.** The server refuses an update while a
  publish is in progress, the client's Step 2 included. A Step 1 that
  arrives during a soft-stop is not answered, a `publish_in_progress`
  that arrives between a Step 2 and the Step 1 confirming it is taken
  as its refusal, and either way the subscription re-handshakes on
  `publish_cleared` and sends the Step 2 then. `Subscribe` has
  returned by that point, and `WaitDelivered` is what returns when
  the Step 2 has gone through. The local document is left as it is
  meanwhile. If the refused Step 2 had in fact landed, the
  re-handshake finds nothing to send. A confirmed Step 2 is done
  with: later publishes do not send it again. A service that sends
  `update_refused` says so outright, for an update made with `Update`
  as well as for a Step 2, and an update it refused is owed and sent
  in the same re-handshake.
- **A handover's update gate.** While a session is being handed over
  to a client on a higher generation, the service refuses updates
  with `handover_in_progress`. That refusal is what tells the client
  the gate is up: from then on the Step 2 is held, as under a
  soft-stop, and the work is owed until
  `generation_handover_postponed` lifts the gate, when the
  subscription re-handshakes and sends it. A handover that completes
  ends the subscription with `session_terminated` `superseded`
  instead; `WaitDelivered` returns that close, and the work stays in
  the local copy to be settled against its state.
- **An update refusal.** The service could not take the Step 2, or
  an update, for another reason — it answers `update_refused` with
  `unavailable`, `rate_limited` or `not_subscribed`. The client does
  not send it again on its own: `WaitDelivered` returns an `*UpdateRefusedError`
  carrying the reason, and a `Resync` sends whatever the session
  lacks. On `not_subscribed` a `Close` may already be on its way,
  which is why nothing re-handshakes by itself.
- **A lineage mismatch.** The session the copy belonged to is gone
  and the document was seeded afresh, so the copy's items cannot be
  merged without duplicating its structure. The server refuses the
  subscribe before it sends anything, and the client returns a
  `*LineageMismatchError` carrying the lineage it declared and the
  session's current one (empty when no session was open: the copy is
  refused for the lineage the subscribe would have seeded). The copy
  is untouched — the caller's own
  document, or `Read` after `Done` when the refusal came on a
  `Resync` — so recover what is worth keeping from it, into a sketch
  for a person to copy across, and subscribe again from an empty
  document.
- **Too much to send.** A Step 2 is capped at `MaxSyncStep2Bytes`
  (1 MiB), and the server refuses a larger one by ending the whole
  connection, again after every reconnect. The client does not send
  it: it gives up the subscription with a `*ResyncTooLargeError` and
  leaves the copy alone — the server's catch-up is held back from it
  until the client has answered, so it is not merged either.
  Recovery is the same as for a mismatch. Subscribing again straight
  away is safe: the client has already told the server to close the
  subscription it gave up, and the new `Subscribe` waits until the
  server has finished answering the old one.

### Generations and handovers

A client declares the configuration it stages with — the
configuration id its codecs run, the one it fetched — with
`WithConfiguration`:

```go
sub, err := c.Subscribe(ctx, docID,
	ecollab.WithConfiguration(configurationID))
```

It travels as `Subscribe.configuration_id`. A client that declares
nothing is **generation 0**. While the service has no generation
registered, nothing is gated and every subscribe is generation 0,
whatever it declares. Once it has, the service ranks each declared
configuration by the generation it is registered under, and a session
runs one configuration for its whole life:

- A read-write subscribe joins only a session of its own
  configuration. One on a higher generation than the open session's
  hands that session over: the session's writers are stopped, its last
  version is written under its own configuration, and it ends. The
  subscribe that asked is answered `generation_handover`, a
  `*GenerationHandoverError`.
- Anything else the gate will not let in is refused
  `generation_refused`, a `*GenerationRefusedError`. A read-only
  subscribe joins only a session of its own configuration and never
  hands anything over. Named documents are never gated.

What a client does on each:

| Close | What to do |
| --- | --- |
| `generation_refused` `retired` or `below_document` | Read the document; take a configuration of at least `required` (a page reloads once its source serves it), then subscribe again. |
| `generation_refused` `unknown` | On a generation: take the current configuration once; alert if it persists. On an exclusive configuration: retry on a backoff. |
| `generation_refused` `occupied` | Read the document; `held_by` names who has it. Subscribe again once that session has ended. |
| `generation_refused` `other_configuration` | An observer a reload cannot help. Read the document; subscribe again once that session has ended. |
| `generation_handover` | Read the document; subscribe again once the session has ended, or after a backoff. `postponed` means its writers are still at work. |
| `session_terminated` `superseded` | Settle the copy against the message's state, then take a configuration of at least `generation` before subscribing again. |
| `session_terminated` `exclusive_idle` | Settle the copy as after a freeze; subscribe again to go on editing. |
| `lineage_mismatch` `superseded` or `exclusive_closed` | Set the copy aside, recover what it holds beyond `version`, subscribe again from empty. |
| `update_refused` `handover_in_progress` | Nothing: the client holds the work until the gate lifts or the session ends. |
| `subscribe_failed` | Retry after a backoff: the service could not place the subscribe. |

**For clients that are not chrome.** The Go client does not
resubscribe by itself after any of these; the caller does, and it has
no watch to tell it when a session has ended, so it retries on a
backoff:

- After `generation_handover`, subscribe again with the same
  configuration on a backoff of a few seconds. Until the session has
  ended the answer is `generation_handover` again; then the subscribe
  starts a new lineage from the version the handover wrote, so
  subscribe with an empty document, not the old copy.
- After `session_terminated` `superseded`, the session's last version
  holds everything the service took. Compare the copy against the
  message's `state_vector` and `delete_set` (`LacksDeletions`), keep
  what is missing, and take a configuration of at least `generation`:
  subscribing again on the old one is refused `below_document`.
- After `generation_refused`, act on its reason as above. For
  `retired` and `below_document`, the same declaration is refused
  until the client runs a configuration of at least `required`, and
  that holds for observers too: a client that cannot change its
  configuration, such as one that declares nothing, can then read the
  document only from the repository. For `occupied` and
  `other_configuration`, read the repository version and retry on a
  backoff.

A client that edits on an instance that registers generations must
declare its configuration before the first registration there: until
then it is generation 0, which the service refuses once its minimum
passes 0, and its sessions are handed over by the first client on a
generation.

### Adopting the session's configuration

A client that runs **no codecs of its own** — one that stages only
through the service's `StageBlocks` and takes its marks from
`DescribeMirror`, as an agent's editing gateway does — is correct at
any registered configuration, as long as it names that configuration
to those calls. It adopts the open session's configuration instead of
declaring one, so it never ends a session people are editing:

```go
sub, err := c.Subscribe(ctx, docID,
	ecollab.AdoptSessionConfiguration())
if err != nil {
	return err
}

configurationID, _ := sub.Configuration()
// Name configurationID to DescribeMirror and StageBlocks.
```

It travels as `Subscribe.adopt_session_configuration`. With a session
open the subscribe joins it, whatever its configuration — a lower
generation than the current one, an exclusive configuration, one below
the document's watermark or the minimum, one already being handed
over — and never hands it over, so it is never answered
`generation_handover`. With none open it starts one at the
configuration `WithConfiguration` declares, or at the current
generation when it declares none, exactly as that declaration would
(and may be refused as it would, `below_document` included).
`Subscription.Configuration` reports the configuration the
subscription is in, from `Synced.configuration_id`: empty for
generation 0, and not reported (`ok` false) for a named document or by
a service too old to say.

What it still meets:

- At a session already being handed over it is a writer like the
  session's others: its updates are refused `handover_in_progress`
  once the gate is up, and the subscription ends `session_terminated`
  `superseded`. Subscribe again with the option, from an empty
  document; it neither renews nor delays the handover.
- `exclusive_idle` and an exclusive session's eviction end it as any
  writer.
- At a session of generation 0 it joins like any other, and
  `Configuration()` reports an empty id. Pass
  `GenerationZeroConfigurationID` (`"generation-0"`) to `DescribeMirror`
  and `StageBlocks` for it: an empty id there names the current
  generation.
- With no session open but a resume row of an older registered
  configuration that its own pages could still resume, it starts at
  that configuration and resumes the lineage, so an agent never ends
  one that people can come back to.
- A session whose configuration this release cannot run is refused
  `subscribe_failed`, retryable, as a declaration of it is.

The service already trusts a client's declaration of the configuration
its codecs run, and adopting gives a caller no access a declaration of
the session's configuration would not: the same permission check, made
first, and only a session already open at a configuration the service
runs. A client that stages with codecs of its own must declare their
configuration with `WithConfiguration` and leave this option off:
adopting would have it write staging the session's configuration may
not read.

### It needs HTTP/2, and that is easy to get wrong

connect-go answers a bidirectional stream that arrived over HTTP/1.1
with a bare `505 HTTP Version Not Supported`, before any handler
runs, and Go only negotiates HTTP/2 through the TLS ALPN handshake.
A client talking to a plain-HTTP endpoint — a pod on the cluster
network, a local instance, a test server — therefore gets HTTP/1.1
and a 505 unless it asks for unencrypted HTTP/2 explicitly:

```go
var t http.Transport

t.Protocols = new(http.Protocols)
t.Protocols.SetHTTP2(true)
t.Protocols.SetUnencryptedHTTP2(true)
```

`ecollab.HTTP2Transport` and `ecollab.HTTP2Client` are exactly that,
and they leave HTTP/1.1 out rather than keeping it as a fallback:
falling back is what produces the 505, so a transport that cannot
reach the stream should fail at the connection instead. The same
requirement reaches the network in front of the pod — an ingress
that does not forward HTTP/2 makes the transport unusable, and
browsers cannot use it at all, which is why the WebSocket exists.

### Authorization

With a `TokenSource` the client owns the connection's authorization:
the stream opens with the source's current token, and a fresh one is
sent as an `auth_refresh` before the current one expires, which is
what keeps a long session from dropping mid-edit. The refreshed
token must be for the same subject — the service counts a refresh
for a different one and drops it. Without a source the HTTP client
carries the bearer and the connection ends when it expires;
`Client.Refresh` is then the caller's to call.

### Errors carry the reason

Two shapes, and `ecollab.Reason` reads both:

- `*CloseError` is the server closing **one** subscription, leaving
  the stream and its other documents alone. It is what a refused
  `Subscribe` returns, and what `Subscription.Err` holds after the
  session was frozen or evicted, and `ecollab.Terminated` decodes a
  `session_terminated` close's message from it. A
  `lineage_mismatch` close arrives as a `*LineageMismatchError`,
  which carries both lineages and the reason and version, and
  unwraps to the `*CloseError`. A `generation_refused` close arrives
  as a `*GenerationRefusedError`, carrying the decoded
  `GenerationRefused`, and a `generation_handover` close as a
  `*GenerationHandoverError`, carrying the decoded
  `GenerationHandover`; both unwrap the same way.
- `*StreamError` is how the stream itself ended: a connection-wide
  refusal is the stream's status rather than a message on it,
  because a Connect stream has one. `Code` is shared between
  reasons — `rate_limited` and `subscription_limit` are both
  `resource_exhausted` — so `Reason` is what to branch on.

A clean half-close is not an error: `Close` and `Err` report `nil`.

### Freeze-snapshotting what you see

`Client.LastServerPing` is the service's most recent time witness,
kept verbatim. Echo it as `SnapshotRequest.client_last_server_ping`
and the service can tell whether this client had seen everything it
had; reformatting the string is how a client fails that check, so it
travels as it arrived. The state vector half of the same check is
`Subscription.StateVector`.

## The wire codecs

Two byte formats the service speaks that are not the document tree
and not the vocabulary. Each is the specification of a format a
program outside the service has to read or write, which is why they
are here rather than in it.

### The WebSocket envelope

`ecollab/envelope` is the multiplexed frame format a browser client
speaks over one WebSocket:

```
varstring doc           // document name; the multiplexing key
varuint   message_type
bytes     payload       // type-specific
```

The doc name is what lets one socket carry any number of documents,
and the layout follows Hocuspocus / y-protocols so an existing
in-browser Yjs client interoperates unchanged. The package encodes
and decodes every frame type in both directions — sync step 1 and 2,
updates and seed-tagged updates, awareness, the `Synced` handshake,
`Close`, stateless events, the server ping, the auth refresh, the
subscribe options and the lifecycle watch frames — so the protocol is
what round-trips through it.

Watching documents for session and presence events takes three
connection-scoped frames, with an empty doc name like the server
ping:

| Frame | Type | Direction | Payload |
| --- | --- | --- | --- |
| `MessageWatch` | 10 | client to server | a `Watch` message |
| `MessageUnwatch` | 11 | client to server | an `Unwatch` message |
| `MessageLifecycle` | 12 | server to client | a varuint subtype, then a `LifecycleEvent` (0) or a `Watching` (1) |

Each message is the binary protobuf encoding of the service's own, so
the WebSocket and the stream share one definition; the envelope
carries the bytes without reading them (`EncodeWatch`,
`EncodeUnwatch`, `EncodeLifecycle`, `DecodeLifecycle`). A server sends
no lifecycle frame to a client that has not watched.

The offline shape rides in the same frames. The server sends a sync
step 1 after its step 2, and the client answers it with a step 2 of
its own, as the stream does. The `Synced` frame's payload is the mode,
the session's lineage and the server's state vector
(`SyncedPayload`; `DecodeSynced` still reads the mode alone, and a
frame from an older server ends after it), and the subscribe-options
frame carries the lineage a client declares under the `lineage` key.

For a repository document or a sketch the `Synced` frame then carries
the session's configuration: a varuint `1` and the configuration id as
a varstring, empty for generation 0
(`SyncedPayload.ConfigurationReported` and `ConfigurationID`). A frame
that does not report one, from a named document or an older server,
ends after the state vector, byte for byte as before, and a decoder
that predates the field stops there. A leading varuint other than `1`
carries no id, which leaves room for a later field. For doc `doc`, mode
`read_write`, no lineage, an empty state vector and generation 0:

```
03646f63070a726561645f777269746500000100
```

`TestSyncedConfigurationWire` pins it, and the frame with an id.

The subscribe-options frame also carries the configuration a client
declares, under the `configuration_id` key: the id's bytes, at most
`MaxConfigurationIDLen` (64), which the encoder and the decoder both
enforce. An empty id is not sent, so a client declaring nothing writes
the frame a client from before the key does, byte for byte. A decoder
that does not know a key skips it on its length prefix, so an older
server ignores it, and this one skips the `owner_revision` key an
unreleased build wrote. For doc `doc`, with nothing declared and with
configuration
`9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08`,
the frames are:

```
03646f630900
03646f63090110636f6e66696775726174696f6e5f6964403966383664303831383834633764363539613266656161306335356164303135613362663466316232623062383232636431356436633135623066303061303038
```

That is `varstring "doc"` (`03646f63`), type 9 (`09`), the option
count, then the key as a varstring (`10` and `configuration_id`) and
the id's 64 bytes behind their length (`40`).
`TestSubscribeOptionsConfigurationWire` pins both.

`AdoptSessionConfiguration` is the `adopt_session_configuration` key
with a one-byte value of `1`, sent only when set, so a client that does
not adopt writes the frame it did before. For doc `doc` adopting with
nothing else set:

```
03646f6309011b61646f70745f73657373696f6e5f636f6e66696775726174696f6e0101
```

`TestSubscribeOptionsAdoptWire` pins it.

Server-side clients do not need it: the `Collaborate` bidirectional
stream carries the same messages as protobuf. The envelope is the
browser half of that pair, and the service converts between the two
in one file.

### The archive record codec

`ecollab/archive` decodes a session's archived updates straight out
of object storage, for an audit or forensic reader that would
otherwise go through the service's RPCs:

```go
records, err := archive.DecodeRecords(chunkBody)
```

A chunk body is the concatenation of records, one per archived stream
entry, carrying the Redis id, the receive timestamp, the originating
subscription, the `ecollab.Encoding` tag and the payload. Chunk
numbers increase monotonically per session, so a session reads in
order by walking the chunks in name order. A truncated body yields
the records that did decode plus `lib0.ErrTruncated`, so a chunk cut
short costs a reader the tail rather than the object.

The format is stable and a record is the only part of the archive
that is a contract: the prefix layout, the `manifest.json` and
`closed.json` markers, the purge tombstone and the drain policy that
decides when a chunk is written are the service's own.

## Development

```sh
make build       # go build -o /dev/null ./...
make vet
make lint        # golangci-lint run
make node-deps   # installs the @slate-yjs/core caret helper under testdata/node
make test
```

`cursor_slate_test.go` needs `node` (20 or later) and the helper's
dependencies, installed at the versions in the committed
`testdata/node/package-lock.json` — `@slate-yjs/core`, `slate`, `yjs`
and `y-protocols`. Moving them is a deliberate change to what the
reader is held to, not an install-time resolution. Without them those
tests skip with a hint and everything else runs; build, vet and lint
never touch node.
