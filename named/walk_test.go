package named_test

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/ttab/ecollab"
	"github.com/ttab/ecollab/named"
	"github.com/ttab/goyjs"
)

// TestWalkToJSONRichTypeTolerant verifies that a named doc containing a
// rich Yjs type (a nested YText) materializes best-effort rather than
// erroring: the YText renders as its plain string and ordinary content is
// unaffected. The fixture is a v2 update produced by yjs (regenerate via
// goyjs's node helper with a Y.Text under the "document" root); the Go
// write API can't create rich types.
func TestWalkToJSONRichTypeTolerant(t *testing.T) {
	raw, err := os.ReadFile("testdata/rich_document_v2.bin")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	doc := goyjs.New()
	defer doc.Close()

	if err := doc.ApplyUpdateV2(raw); err != nil {
		t.Fatalf("apply fixture: %v", err)
	}

	out, err := named.WalkToJSON(doc, ecollab.RootName)
	if err != nil {
		t.Fatalf("WalkToJSON: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if got["title"] != "a title" {
		t.Errorf("title = %v, want %q", got["title"], "a title")
	}

	if got["body"] != "hello rich" {
		t.Errorf("body (YText) = %v, want %q", got["body"], "hello rich")
	}

	meta, ok := got["meta"].(map[string]any)
	if !ok {
		t.Fatalf("meta = %v, want map", got["meta"])
	}

	if meta["lang"] != "en" {
		t.Errorf("meta.lang = %v, want %q", meta["lang"], "en")
	}
}

// TestWalkToJSONPlainDoc confirms an ordinary YMap/YArray/string doc — the
// conventional named-doc shape, built with the Go write API — walks to the
// expected JSON and is unaffected by the rich-type handling.
func TestWalkToJSONPlainDoc(t *testing.T) {
	doc := goyjs.New()
	defer doc.Close()

	if err := doc.MapSetString(ecollab.RootName, "name", "bookmarks"); err != nil {
		t.Fatalf("MapSetString: %v", err)
	}

	if err := doc.MapSet(ecollab.RootName, "tags", goyjs.ArrayValue(
		goyjs.String("a"), goyjs.String("b"),
	)); err != nil {
		t.Fatalf("MapSet array: %v", err)
	}

	out, err := named.WalkToJSON(doc, ecollab.RootName)
	if err != nil {
		t.Fatalf("WalkToJSON: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if got["name"] != "bookmarks" {
		t.Errorf("name = %v, want %q", got["name"], "bookmarks")
	}

	tags, ok := got["tags"].([]any)
	if !ok || len(tags) != 2 || tags[0] != "a" || tags[1] != "b" {
		t.Errorf("tags = %v, want [a b]", got["tags"])
	}
}

// TestWalkToJSONStructuredText: a field stored the way a slate-yjs
// editor stores it - a YXmlText whose delta is embedded block
// YXmlTexts with node attributes and formatted runs - renders as ""
// by default and whole with WithStructuredText.
func TestWalkToJSONStructuredText(t *testing.T) {
	doc := goyjs.New()
	defer doc.Close()

	body := goyjs.XMLTextValue(nil, goyjs.Delta{
		goyjs.Embed(goyjs.XMLTextValue(goyjs.Attrs{
			"id":   goyjs.String("para-1"),
			"type": goyjs.String("core/text"),
		}, goyjs.Delta{
			goyjs.Insert("plain ", nil),
			goyjs.Insert("bold", goyjs.Attrs{"core/bold": goyjs.Bool(true)}),
		}), nil),
	})

	if err := doc.MapSet(ecollab.RootName, "body", body); err != nil {
		t.Fatalf("MapSet: %v", err)
	}

	if err := doc.MapSetString(ecollab.RootName, "title", "a title"); err != nil {
		t.Fatalf("MapSetString: %v", err)
	}

	plain := walk(t, doc)

	if plain["body"] != "" {
		t.Errorf("plain body = %#v, want the embeds dropped", plain["body"])
	}

	got := walk(t, doc, named.WithStructuredText())

	want := map[string]any{
		"title": "a title",
		"body": map[string]any{
			"_yjs": "xmltext",
			"delta": []any{
				map[string]any{
					"embed": map[string]any{
						"_yjs": "xmltext",
						"attributes": map[string]any{
							"id":   "para-1",
							"type": "core/text",
						},
						"delta": []any{
							map[string]any{"insert": "plain "},
							map[string]any{
								"insert":     "bold",
								"attributes": map[string]any{"core/bold": true},
							},
						},
					},
				},
			},
		},
	}

	if !reflect.DeepEqual(got, want) {
		gotJSON, _ := json.MarshalIndent(got, "", "  ")
		wantJSON, _ := json.MarshalIndent(want, "", "  ")

		t.Errorf("structured walk:\n%s\nwant:\n%s", gotJSON, wantJSON)
	}
}

// TestWalkToJSONStructuredYText: a YText from yjs renders as a delta
// with WithStructuredText, and the plain types beside it are unchanged.
func TestWalkToJSONStructuredYText(t *testing.T) {
	raw, err := os.ReadFile("testdata/rich_document_v2.bin")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	doc := goyjs.New()
	defer doc.Close()

	if err := doc.ApplyUpdateV2(raw); err != nil {
		t.Fatalf("apply fixture: %v", err)
	}

	got := walk(t, doc, named.WithStructuredText())

	want := map[string]any{
		"_yjs":  "text",
		"delta": []any{map[string]any{"insert": "hello rich"}},
	}

	if !reflect.DeepEqual(got["body"], want) {
		t.Errorf("body = %#v, want %#v", got["body"], want)
	}

	if got["title"] != "a title" {
		t.Errorf("title = %v, want %q", got["title"], "a title")
	}
}

func walk(t *testing.T, doc *goyjs.Doc, opts ...named.WalkOption) map[string]any {
	t.Helper()

	out, err := named.WalkToJSON(doc, ecollab.RootName, opts...)
	if err != nil {
		t.Fatalf("WalkToJSON: %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	return got
}
