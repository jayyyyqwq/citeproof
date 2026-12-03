package support

import (
	"math"
	"strings"
	"testing"
)

func TestExtractText(t *testing.T) {
	raw := `<html><head><style>p{x:y}</style><script>var a="six years";</script></head>
	<!-- hidden --><body><p>Claims &amp; limits</p><p>within <b>six</b> years</p></body></html>`
	got := ExtractText(raw)
	if want := "Claims & limits within six years"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestContentTokens(t *testing.T) {
	got := strings.Join(ContentTokens("The claim is that A tenant MUST pay, within 30 days."), " ")
	if want := "claim tenant pay within 30 days"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestScoreFullAndNoSupport(t *testing.T) {
	page := "Time limits. A claim arising from a written contract must be brought within six years of the breach."
	full, passage := Score("A claim for breach of a written contract must be brought within six years.", page)
	if full < 0.85 {
		t.Fatalf("expected strong support, got %v", full)
	}
	if !strings.Contains(passage, "written contract") {
		t.Fatalf("passage should hold the supporting text, got %q", passage)
	}
	none, _ := Score("Tenants must give ninety days written notice.", "Agree the deposit and keep a copy.")
	if none > 0.2 {
		t.Fatalf("expected almost no support, got %v", none)
	}
}

func TestScoreIgnoresWordsScatteredAcrossALongPage(t *testing.T) {
	filler := strings.Repeat("lorem ipsum dolor sit amet ", 200)
	page := "contract " + filler + " limitation " + filler + " breach " + filler + " years"
	got, _ := Score("limitation breach contract years", page)
	if got > 0.5 {
		t.Fatalf("scattered words should not count as support, got %v", got)
	}
}

func TestScoreEmptyInputs(t *testing.T) {
	for _, tc := range [][2]string{{"", "text"}, {"claim words", ""}, {"the and of", "the and of"}} {
		if got, _ := Score(tc[0], tc[1]); math.Abs(got) > 1e-9 {
			t.Fatalf("Score(%q, %q) = %v, want 0", tc[0], tc[1], got)
		}
	}
}
