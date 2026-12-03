// Package model holds the plain data types shared by every other package.
package model

// Citation is one source an answer points at, with the claim it is cited for.
type Citation struct {
	URL   string `json:"url"`
	Claim string `json:"claim"`
}

// Item is one answer to audit. GoldURLs, when present, lists the sources a
// correct answer should cite, which enables recall and strict F1.
type Item struct {
	ID        string     `json:"id"`
	Model     string     `json:"model,omitempty"` // model that wrote the answer
	Citations []Citation `json:"citations"`
	GoldURLs  []string   `json:"gold_urls,omitempty"`
}

type Status string

const (
	Supported   Status = "supported"
	Unsupported Status = "unsupported"
	Unreachable Status = "unreachable"
)

// CitationResult is the audit outcome for one citation.
type CitationResult struct {
	URL        string  `json:"url"`
	Claim      string  `json:"claim"`
	Status     Status  `json:"status"`
	HTTPStatus int     `json:"http_status,omitempty"`
	Score      float64 `json:"score"`
	Method     string  `json:"method"` // "lexical" or "llm"
	Passage    string  `json:"passage,omitempty"`
	Reason     string  `json:"reason,omitempty"`
	InGold     *bool   `json:"in_gold,omitempty"`
}

// ItemResult is the audit outcome for one answer.
type ItemResult struct {
	ID         string           `json:"id"`
	Results    []CitationResult `json:"results"`
	Precision  float64          `json:"precision"`
	Recall     *float64         `json:"recall,omitempty"`
	StrictF1   *float64         `json:"strict_f1,omitempty"`
	SelfGraded bool             `json:"self_graded,omitempty"`
}

// Summary aggregates a whole run.
type Summary struct {
	Items          int      `json:"items"`
	Citations      int      `json:"citations"`
	Reachable      int      `json:"reachable"`
	Supported      int      `json:"supported"`
	ReachableRate  float64  `json:"reachable_rate"`
	SupportedRate  float64  `json:"supported_rate"`
	MeanStrictF1   *float64 `json:"mean_strict_f1,omitempty"`
	SelfGradedRuns int      `json:"self_graded_items,omitempty"`
}
