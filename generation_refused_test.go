package ecollab_test

import (
	"reflect"
	"testing"

	"github.com/ttab/ecollab"
)

const testConfigurationID = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"

// TestGenerationRefusedRoundTrip pins the JSON of each reason, held_by
// set for occupied only, and decodes it back.
func TestGenerationRefusedRoundTrip(t *testing.T) {
	cases := []struct {
		in   ecollab.GenerationRefused
		want string
	}{
		{
			in: ecollab.GenerationRefused{
				Reason:             ecollab.GenerationRefusedBelowDocument,
				Declared:           testConfigurationID,
				DeclaredGeneration: 8,
				Required:           9,
				Current:            9,
				Minimum:            7,
			},
			want: `{"reason":"below_document","declared":"` + testConfigurationID +
				`","declared_generation":8,"required":9,"current":9,"minimum":7}`,
		},
		{
			in: ecollab.GenerationRefused{
				Reason:             ecollab.GenerationRefusedOccupied,
				Declared:           testConfigurationID,
				DeclaredGeneration: 9,
				Required:           9,
				Current:            9,
				Minimum:            7,
				HeldBy:             []string{"core://user/anna", "core://user/bo"},
			},
			want: `{"reason":"occupied","declared":"` + testConfigurationID +
				`","declared_generation":9,"required":9,"current":9,"minimum":7,` +
				`"held_by":["core://user/anna","core://user/bo"]}`,
		},
		{
			// Generation 0 declares no configuration, and is retired
			// once the minimum passes it.
			in: ecollab.GenerationRefused{
				Reason:   ecollab.GenerationRefusedRetired,
				Required: 3,
				Current:  4,
				Minimum:  3,
			},
			want: `{"reason":"retired","declared":"","declared_generation":0,` +
				`"required":3,"current":4,"minimum":3}`,
		},
		{
			in: ecollab.GenerationRefused{
				Reason:   ecollab.GenerationRefusedUnknown,
				Declared: testConfigurationID,
				Required: 9,
				Current:  9,
				Minimum:  7,
			},
			want: `{"reason":"unknown","declared":"` + testConfigurationID +
				`","declared_generation":0,"required":9,"current":9,"minimum":7}`,
		},
		{
			in: ecollab.GenerationRefused{
				Reason:             ecollab.GenerationRefusedOtherConfiguration,
				Declared:           testConfigurationID,
				DeclaredGeneration: 10,
				Required:           9,
				Current:            10,
				Minimum:            7,
			},
			want: `{"reason":"other_configuration","declared":"` + testConfigurationID +
				`","declared_generation":10,"required":9,"current":10,"minimum":7}`,
		},
	}

	for _, c := range cases {
		t.Run(string(c.in.Reason), func(t *testing.T) {
			msg := ecollab.EncodeGenerationRefused(c.in)
			if msg != c.want {
				t.Errorf("encoded = %s, want %s", msg, c.want)
			}

			out, err := ecollab.DecodeGenerationRefused(msg)
			if err != nil {
				t.Fatalf("decode: %v", err)
			}

			if !reflect.DeepEqual(out, c.in) {
				t.Errorf("round trip = %+v, want %+v", out, c.in)
			}
		})
	}
}

// TestGenerationRefusedUnknownReason: a reason this build does not
// know decodes as itself, never as an error, and unknown fields are
// ignored.
func TestGenerationRefusedUnknownReason(t *testing.T) {
	out, err := ecollab.DecodeGenerationRefused(
		`{"reason":"from_the_future","declared":"abc","required":4,"extra":true}`)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if out.Reason != "from_the_future" || out.Declared != "abc" || out.Required != 4 {
		t.Errorf("decoded = %+v", out)
	}

	if _, err := ecollab.DecodeGenerationRefused("not json"); err == nil {
		t.Error("decoding prose succeeded")
	}
}
