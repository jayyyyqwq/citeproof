// Package demo serves a few local pages and matching sample answers, so the
// tool can be tried offline and gives the same result every time.
package demo

import (
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/jayyyyqwq/citeproof/internal/model"
)

const statutePage = `<html><head><title>Limitation Act</title><style>body{color:red}</style></head>
<body><h1>Time limits for claims</h1>
<p>A claim arising from a written contract must be brought within six years of the breach.</p>
<p>Claims in tort have a different period.</p></body></html>`

const tenancyPage = `<html><body><h1>Renting a home</h1>
<p>Agree the deposit and the rent in the tenancy agreement and keep a copy.</p>
<p>Ask the landlord for an inventory of the furniture.</p></body></html>`

// Start launches the local server and returns its address, the sample items
// and a stop function.
func Start() (baseURL string, items []model.Item, stop func()) {
	mux := http.NewServeMux()
	page := func(body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, body)
		}
	}
	mux.HandleFunc("/limitation-act", page(statutePage))
	mux.HandleFunc("/renting", page(tenancyPage))
	srv := httptest.NewServer(mux)
	base := srv.URL

	items = []model.Item{
		{
			ID: "contract-deadline",
			Citations: []model.Citation{
				{URL: base + "/limitation-act", Claim: "A claim for breach of a written contract must be brought within six years."},
				{URL: base + "/renting", Claim: "A landlord must give ninety days written notice before ending a tenancy."},
				{URL: base + "/repealed-statute", Claim: "The old Statute of Frauds still requires all contracts to be in writing."},
			},
			GoldURLs: []string{base + "/limitation-act"},
		},
		{
			ID: "deposit-copy",
			Citations: []model.Citation{
				{URL: base + "/renting", Claim: "Keep a copy of the tenancy agreement that sets the deposit and the rent."},
			},
		},
	}
	return base, items, srv.Close
}
