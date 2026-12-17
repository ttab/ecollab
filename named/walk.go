package named

import (
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/ttab/goyjs"
)

// WalkToJSON materializes a named-doc Y.Doc into JSON. Named docs are
// conventionally restricted to the YMap / YArray / string trinity (see
// the README, under "Allowed Yjs types in named documents"), but the
// transport itself is type-agnostic, so a client can land a rich Yjs type
// in a named doc. The walk renders any such type best-effort rather than
// failing: text types become their plain string, YXmlElement its
// serialized XML, and the non-stringable shared types a structured
// {"_yjs":...} marker. The only error a caller sees is a json.Marshal
// failure.
//
// The Doc's root YMap with the given name is the entry point. If
// the root is empty or absent the function returns "{}".
//
// The caller must NOT hold a ReadTxn on doc when calling: a ReadTxn
// holds the Doc's mutex until it commits, so opening a second one
// blocks forever. Resolving the root before the transaction is the
// idiomatic order, not a requirement.
func WalkToJSON(
	doc *goyjs.Doc, rootName string, opts ...WalkOption,
) ([]byte, error) {
	var o walkOptions

	for _, opt := range opts {
		opt(&o)
	}

	w := walker{opts: o}

	root := doc.Map(rootName)

	txn := doc.NewReadTxn()
	defer txn.Commit()

	if root == nil || root.Len(txn) == 0 {
		return []byte("{}"), nil
	}

	b, err := json.Marshal(w.walkMap(root, txn))
	if err != nil {
		return nil, fmt.Errorf("marshal named document: %w", err)
	}

	return b, nil
}

// WalkOption configures WalkToJSON.
type WalkOption func(*walkOptions)

type walkOptions struct {
	structuredText bool
}

// WithStructuredText renders the rich shared types as their structure
// instead of their string: a YText or YXmlText becomes
//
//	{"_yjs": "text" | "xmltext", "attributes": {...},
//	 "delta": [{"insert": "...", "attributes": {...}},
//	           {"embed": <value>, "attributes": {...}}]}
//
// with the node attributes (YXmlText only) and each run's format
// attributes left out when empty, and an embedded shared type walked
// the same way, so a field whose blocks are nested YXmlText nodes -
// the shape a slate-yjs editor stores under _collab - reads whole. A
// YXmlElement becomes {"_yjs": "xmlelement", "tag", "attributes",
// "children"} and a YXmlFragment {"_yjs": "fragment", "children"}.
//
// Without it the walk renders those types as strings, which drops
// every embed and attribute: a text made only of embedded blocks
// renders as "".
func WithStructuredText() WalkOption {
	return func(o *walkOptions) {
		o.structuredText = true
	}
}

type walker struct {
	opts walkOptions
}

func (w walker) walkMap(m *goyjs.Map, txn *goyjs.ReadTxn) map[string]any {
	out := make(map[string]any, m.Len(txn))

	m.ForEach(txn, func(key string, v goyjs.Value) bool {
		out[key] = w.convert(v, txn)

		return true
	})

	return out
}

func (w walker) walkArray(a *goyjs.Array, txn *goyjs.ReadTxn) []any {
	out := make([]any, 0, a.Len())

	a.ForEach(txn, func(_ int, v goyjs.Value) bool {
		out = append(out, w.convert(v, txn))

		return true
	})

	return out
}

// yjsTypeKey is the key the marker objects for non-stringable shared
// types carry, so an inspecting client can tell "this is an opaque Yjs
// type" from an ordinary object.
const yjsTypeKey = "_yjs"

// convert maps a goyjs Value into the corresponding JSON-shaped Go value.
// Named docs are conventionally constrained to YMap / YArray / string plus
// JSON scalars, but rich Yjs types are rendered best-effort so inspection
// never fails: text types as their plain string, YXmlElement as serialized
// XML, binary as base64, and the non-stringable shared types (fragment,
// subdoc, weak) plus any unknown future kind as a {"_yjs":...} marker.
func (w walker) convert(v goyjs.Value, txn *goyjs.ReadTxn) any {
	if w.opts.structuredText {
		switch v.Kind() { //nolint:exhaustive // the rest fall through to the plain rendering
		case goyjs.KindText:
			return w.richText("text", v, txn)
		case goyjs.KindXMLText:
			return w.richText("xmltext", v, txn)
		case goyjs.KindXMLElem:
			return w.xmlNode(map[string]any{
				yjsTypeKey: "xmlelement",
				"tag":      v.Tag(),
			}, v, txn)
		case goyjs.KindXMLFrag:
			return w.xmlNode(map[string]any{
				yjsTypeKey: "fragment",
			}, v, txn)
		}
	}

	switch v.Kind() {
	case goyjs.KindMap:
		return w.walkMap(v.Map(), txn)
	case goyjs.KindArray:
		return w.walkArray(v.Array(), txn)
	case goyjs.KindString:
		return v.String()
	case goyjs.KindBool:
		return v.Bool()
	case goyjs.KindInt:
		return v.Int()
	case goyjs.KindFloat:
		return v.Float()
	case goyjs.KindNull, goyjs.KindUndefined:
		return nil
	case goyjs.KindJSONArray:
		out := make([]any, 0, len(v.JSONArray()))
		for _, el := range v.JSONArray() {
			out = append(out, w.convert(el, txn))
		}

		return out
	case goyjs.KindJSONMap:
		out := make(map[string]any, len(v.JSONMap()))
		for k, el := range v.JSONMap() {
			out[k] = w.convert(el, txn)
		}

		return out
	case goyjs.KindText, goyjs.KindXMLText, goyjs.KindXMLElem:
		// Rich text/XML shared types. Render their string content
		// (plain text, or serialized XML for elements) rather than
		// failing the walk.
		s, _ := v.RichString()

		return s
	case goyjs.KindBytes:
		return base64.StdEncoding.EncodeToString(v.Bytes())
	case goyjs.KindXMLFrag:
		return map[string]any{yjsTypeKey: "fragment"}
	case goyjs.KindDoc:
		return map[string]any{yjsTypeKey: "subdoc"}
	case goyjs.KindWeak:
		return map[string]any{yjsTypeKey: "weak"}
	default:
		return map[string]any{yjsTypeKey: "unknown"}
	}
}

// richText renders a YText or YXmlText as its node attributes and its
// delta, for WithStructuredText.
func (w walker) richText(
	kind string, v goyjs.Value, txn *goyjs.ReadTxn,
) map[string]any {
	out := map[string]any{yjsTypeKey: kind}

	if attrs := w.attributes(v.Attributes(), txn); attrs != nil {
		out["attributes"] = attrs
	}

	runs := v.Delta()
	delta := make([]any, 0, len(runs))

	for _, run := range runs {
		op := make(map[string]any, 2)

		if run.Embed != nil {
			op["embed"] = w.convert(*run.Embed, txn)
		} else {
			op["insert"] = run.Text
		}

		if attrs := w.attributes(run.Attributes, txn); attrs != nil {
			op["attributes"] = attrs
		}

		delta = append(delta, op)
	}

	out["delta"] = delta

	return out
}

// xmlNode adds a YXmlElement's or YXmlFragment's attributes and
// children to out, for WithStructuredText.
func (w walker) xmlNode(
	out map[string]any, v goyjs.Value, txn *goyjs.ReadTxn,
) map[string]any {
	if attrs := w.attributes(v.Attributes(), txn); attrs != nil {
		out["attributes"] = attrs
	}

	children := v.Children()
	rendered := make([]any, 0, len(children))

	for _, child := range children {
		rendered = append(rendered, w.convert(child, txn))
	}

	out["children"] = rendered

	return out
}

// attributes renders node or format attributes, or nil when there are
// none.
func (w walker) attributes(
	attrs map[string]goyjs.Value, txn *goyjs.ReadTxn,
) map[string]any {
	if len(attrs) == 0 {
		return nil
	}

	out := make(map[string]any, len(attrs))

	for k, a := range attrs {
		out[k] = w.convert(a, txn)
	}

	return out
}
