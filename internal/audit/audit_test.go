package audit

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jayyyyqwq/citeproof/internal/fetch"
	"github.com/jayyyyqwq/citeproof/internal/judge"
	"github.com/jayyyyqwq/citeproof/internal/model"
)

type fakeJudge struct {
	verdict judge.Verdict
	err     error
	calls   int
}

func (f *fakeJudge) Judge(context.Context, string, string) (judge.Verdict, error) {
	f.calls++
	return f.verdict, f.err
}

func testServer(t *testing.T) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/good", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<p>A written contract claim must be brought within six years.</p>"))
	})
	mux.HandleFunc("/other", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<p>Keep a copy of the tenancy agreement.</p>"))
	})
	mux.HandleFunc("/pdf", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("%PDF-1.4"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

func auditor() *Auditor {
	return &Auditor{Fetcher: fetch.New(5*time.Second, true), Threshold: 0.6}
}

const claim = "A claim for breach of a written contract must be brought within six years."

func approx(t *testing.T, got *float64, want float64) {
	t.Helper()
	if got == nil || math.Abs(*got-want) > 1e-9 {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestStatuses(t *testing.T) {
	base := testServer(t)
	res := auditor().Item(context.Background(), model.Item{ID: "x", Citations: []model.Citation{
		{URL: base + "/good", Claim: claim},
		{URL: base + "/other", Claim: claim},
		{URL: base + "/missing", Claim: claim},
		{URL: base + "/pdf", Claim: claim},
	}})
	want := []model.Status{model.Supported, model.Unsupported, model.Unreachable, model.Unsupported}
	for i, w := range want {
		if res.Results[i].Status != w {
			t.Errorf("citation %d: status %q, want %q (%+v)", i, res.Results[i].Status, w, res.Results[i])
		}
	}
	if res.Precision != 0.25 {
		t.Errorf("precision = %v, want 0.25", res.Precision)
	}
	if res.Recall != nil || res.StrictF1 != nil {
		t.Error("no gold sources, so recall and strict F1 must be absent")
	}
}

func TestStrictF1WithGold(t *testing.T) {
	base := testServer(t)
	res := auditor().Item(context.Background(), model.Item{
		ID: "g",
		Citations: []model.Citation{
			{URL: base + "/good", Claim: claim},
			{URL: base + "/other", Claim: claim},
		},
		GoldURLs: []string{base + "/good/", base + "/never-cited"},
	})
	// 1 of 2 citations is supported and gold; 1 of 2 gold sources is covered.
	approx(t, res.Recall, 0.5)
	approx(t, res.StrictF1, 0.5)
	if res.Results[0].InGold == nil || !*res.Results[0].InGold {
		t.Error("trailing slash should not stop a gold match")
	}
}

func TestJudgeOverridesLexicalAndSkipsHopelessCases(t *testing.T) {
	base := testServer(t)
	j := &fakeJudge{verdict: judge.Verdict{Label: judge.Unsupported, Confidence: 0.9, Reason: "wrong period"}}
	a := auditor()
	a.Judge = j
	res := a.Item(context.Background(), model.Item{ID: "j", Citations: []model.Citation{
		{URL: base + "/good", Claim: claim},
		{URL: base + "/other", Claim: "Ninety days notice is mandatory for every eviction."},
	}})
	if res.Results[0].Status != model.Unsupported || res.Results[0].Method != "llm" || res.Results[0].Reason != "wrong period" {
		t.Errorf("judge verdict not applied: %+v", res.Results[0])
	}
	if j.calls != 1 {
		t.Errorf("judge called %d times, want 1 (the second claim shares almost no words with its page)", j.calls)
	}
}

func TestJudgeFailureKeepsLexicalResult(t *testing.T) {
	base := testServer(t)
	a := auditor()
	a.Judge = &fakeJudge{err: errors.New("down")}
	res := a.Item(context.Background(), model.Item{ID: "f", Citations: []model.Citation{{URL: base + "/good", Claim: claim}}})
	if r := res.Results[0]; r.Status != model.Supported || r.Method != "lexical" || r.Reason == "" {
		t.Fatalf("expected lexical result with a note, got %+v", r)
	}
}

func TestSelfGradingIsFlagged(t *testing.T) {
	base := testServer(t)
	a := auditor()
	a.Judge = &fakeJudge{verdict: judge.Verdict{Label: judge.Supported}}
	a.JudgeModel = "Model-A"
	it := model.Item{ID: "s", Model: "model-a", Citations: []model.Citation{{URL: base + "/good", Claim: claim}}}
	if !a.Item(context.Background(), it).SelfGraded {
		t.Fatal("same model writing and judging must be flagged")
	}
	it.Model = "model-b"
	if a.Item(context.Background(), it).SelfGraded {
		t.Fatal("different models must not be flagged")
	}
}

func TestSummarize(t *testing.T) {
	f1 := 0.5
	s := Summarize([]model.ItemResult{
		{Results: []model.CitationResult{{Status: model.Supported}, {Status: model.Unreachable}}, StrictF1: &f1},
		{Results: []model.CitationResult{{Status: model.Unsupported}, {Status: model.Supported}}},
	})
	if s.Items != 2 || s.Citations != 4 || s.Reachable != 3 || s.Supported != 2 {
		t.Fatalf("unexpected counts %+v", s)
	}
	if s.ReachableRate != 0.75 || s.SupportedRate != 0.5 {
		t.Fatalf("unexpected rates %+v", s)
	}
	approx(t, s.MeanStrictF1, 0.5)
}

func TestCanon(t *testing.T) {
	if got, want := Canon("HTTPS://www.Example.com/Path/?q=1#frag"), "https://example.com/Path?q=1"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if Canon("https://example.com/a/") != Canon("https://example.com/a") {
		t.Fatal("trailing slash should be ignored")
	}
}

func TestRecallNeverExceedsOneWhenAGoldSourceIsCitedTwice(t *testing.T) {
	base := testServer(t)
	res := auditor().Item(context.Background(), model.Item{
		ID: "dup",
		Citations: []model.Citation{
			{URL: base + "/good", Claim: claim},
			{URL: base + "/good/", Claim: claim},
		},
		GoldURLs: []string{base + "/good"},
	})
	if res.Recall == nil || *res.Recall != 1 {
		t.Fatalf("recall = %v, want exactly 1", res.Recall)
	}
	if res.StrictF1 == nil || *res.StrictF1 > 1 {
		t.Fatalf("strict F1 = %v, must not exceed 1", res.StrictF1)
	}
}
