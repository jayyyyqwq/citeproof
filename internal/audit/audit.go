// Package audit checks every citation of an answer and scores the answer.
package audit

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"

	"github.com/jayyyyqwq/citeproof/internal/fetch"
	"github.com/jayyyyqwq/citeproof/internal/judge"
	"github.com/jayyyyqwq/citeproof/internal/model"
	"github.com/jayyyyqwq/citeproof/internal/support"
)

// Judge decides, from a passage alone, whether it backs a claim.
type Judge interface {
	Judge(ctx context.Context, claim, passage string) (judge.Verdict, error)
}

type Auditor struct {
	Fetcher    *fetch.Fetcher
	Threshold  float64 // lexical score needed to call a citation supported
	Judge      Judge   // optional
	JudgeModel string  // used only to flag self-grading
}

// minLexicalForJudge skips the paid judge when the page shares almost nothing
// with the claim; that case is unsupported without asking anyone.
const minLexicalForJudge = 0.3

func (a *Auditor) Item(ctx context.Context, it model.Item) model.ItemResult {
	gold := map[string]struct{}{}
	for _, g := range it.GoldURLs {
		gold[Canon(g)] = struct{}{}
	}

	res := model.ItemResult{ID: it.ID, Results: make([]model.CitationResult, 0, len(it.Citations))}
	supported, supportedInGold := 0, 0
	goldCovered := map[string]struct{}{} // distinct gold URLs with a supported citation
	for _, c := range it.Citations {
		r := a.citation(ctx, c)
		if len(gold) > 0 {
			_, in := gold[Canon(c.URL)]
			r.InGold = &in
			if in && r.Status == model.Supported {
				supportedInGold++
				goldCovered[Canon(c.URL)] = struct{}{}
			}
		}
		if r.Status == model.Supported {
			supported++
		}
		res.Results = append(res.Results, r)
	}

	if n := len(it.Citations); n > 0 {
		res.Precision = float64(supported) / float64(n)
	}
	if len(gold) > 0 {
		strictPrecision := 0.0
		if n := len(it.Citations); n > 0 {
			strictPrecision = float64(supportedInGold) / float64(n)
		}
		recall := float64(len(goldCovered)) / float64(len(gold))
		f1 := harmonic(strictPrecision, recall)
		res.Recall, res.StrictF1 = &recall, &f1
	}
	res.SelfGraded = a.Judge != nil && it.Model != "" && strings.EqualFold(it.Model, a.JudgeModel)
	return res
}

func (a *Auditor) citation(ctx context.Context, c model.Citation) model.CitationResult {
	r := model.CitationResult{URL: c.URL, Claim: c.Claim, Method: "lexical"}

	page := a.Fetcher.Get(ctx, c.URL)
	r.HTTPStatus = page.Status
	switch {
	case page.Err != nil:
		r.Status, r.Reason = model.Unreachable, page.Err.Error()
		return r
	case page.Status >= 400:
		r.Status, r.Reason = model.Unreachable, fmt.Sprintf("http %d", page.Status)
		return r
	case !fetch.IsText(page.ContentType):
		r.Status, r.Reason = model.Unsupported, "not a text page ("+page.ContentType+")"
		return r
	}

	text := page.Body
	if strings.Contains(strings.ToLower(page.ContentType), "html") || strings.Contains(text, "<html") {
		text = support.ExtractText(text)
	}
	r.Score, r.Passage = support.Score(c.Claim, text)

	r.Status = model.Unsupported
	if r.Score >= a.Threshold {
		r.Status = model.Supported
	}
	if a.Judge != nil && r.Score >= minLexicalForJudge {
		a.applyJudge(ctx, &r)
	}
	return r
}

func (a *Auditor) applyJudge(ctx context.Context, r *model.CitationResult) {
	v, err := a.Judge.Judge(ctx, r.Claim, r.Passage)
	if err != nil {
		r.Reason = "judge failed, kept lexical result: " + err.Error()
		return
	}
	r.Method, r.Reason = "llm", v.Reason
	r.Score = v.Confidence
	r.Status = model.Unsupported
	if v.Label == judge.Supported {
		r.Status = model.Supported
	}
}

// Run audits all items with a fixed worker pool and returns results in input order.
func (a *Auditor) Run(ctx context.Context, items []model.Item, workers int, progress func(done, total int)) []model.ItemResult {
	out := make([]model.ItemResult, len(items))
	jobs := make(chan int)
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	for range max(1, workers) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				out[i] = a.Item(ctx, items[i])
				if progress != nil {
					mu.Lock()
					done++
					progress(done, len(items))
					mu.Unlock()
				}
			}
		}()
	}
	for i := range items {
		select {
		case jobs <- i:
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			return out
		}
	}
	close(jobs)
	wg.Wait()
	return out
}

// Summarize rolls item results up into run-level numbers.
func Summarize(results []model.ItemResult) model.Summary {
	var s model.Summary
	var f1Sum float64
	var f1N int
	for _, r := range results {
		s.Items++
		for _, c := range r.Results {
			s.Citations++
			if c.Status != model.Unreachable {
				s.Reachable++
			}
			if c.Status == model.Supported {
				s.Supported++
			}
		}
		if r.StrictF1 != nil {
			f1Sum += *r.StrictF1
			f1N++
		}
		if r.SelfGraded {
			s.SelfGradedRuns++
		}
	}
	if s.Citations > 0 {
		s.ReachableRate = float64(s.Reachable) / float64(s.Citations)
		s.SupportedRate = float64(s.Supported) / float64(s.Citations)
	}
	if f1N > 0 {
		mean := f1Sum / float64(f1N)
		s.MeanStrictF1 = &mean
	}
	return s
}

// Canon makes URLs comparable: lower-case host without "www.", no fragment,
// no trailing slash.
func Canon(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return strings.TrimSpace(raw)
	}
	host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	return strings.ToLower(u.Scheme) + "://" + host + strings.TrimRight(u.EscapedPath(), "/") + queryPart(u)
}

func queryPart(u *url.URL) string {
	if u.RawQuery == "" {
		return ""
	}
	return "?" + u.RawQuery
}

func harmonic(p, r float64) float64 {
	if p+r == 0 {
		return 0
	}
	return 2 * p * r / (p + r)
}
