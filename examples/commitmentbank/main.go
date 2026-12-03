package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"time"

	"github.com/jayyyyqwq/citeproof/internal/audit"
	"github.com/jayyyyqwq/citeproof/internal/fetch"
	"github.com/jayyyyqwq/citeproof/internal/model"
)

const dataset = "https://datasets-server.huggingface.co/first-rows?dataset=aps%2Fsuper_glue&config=cb&split=validation"

type pair struct {
	Index   int    `json:"idx"`
	Premise string `json:"premise"`
	Claim   string `json:"hypothesis"`
	Label   int    `json:"label"`
}

func main() {
	client := http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(dataset)
	if err != nil {
		log.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		log.Fatal(resp.Status)
	}
	var data struct {
		Rows []struct {
			Row       pair
			Truncated []string `json:"truncated_cells"`
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		log.Fatal(err)
	}
	pairs := make([]pair, len(data.Rows))
	for i, row := range data.Rows {
		if len(row.Truncated) > 0 || row.Row.Index != i || row.Row.Label < 0 || row.Row.Label > 2 {
			log.Fatal("Unexpected dataset row")
		}
		pairs[i] = row.Row
	}
	frozen, err := json.Marshal(pairs)
	if err != nil {
		log.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(frozen)) != "0ed9cff8955247b4159e0e3c1ff19322d978035c32bdfd431a49b3a9a49d8a8e" {
		log.Fatal("Validation data changed")
	}
	if len(pairs) != 56 {
		log.Fatal("Expected 56 validation pairs")
	}
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	items := make([]model.Item, 0, len(pairs))
	for _, p := range pairs {
		path := "/" + strconv.Itoa(p.Index)
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			fmt.Fprint(w, p.Premise)
		})
		items = append(items, model.Item{ID: strconv.Itoa(p.Index), Citations: []model.Citation{{URL: server.URL + path, Claim: p.Claim}}})
	}
	a := audit.Auditor{Fetcher: fetch.New(5*time.Second, true), Threshold: 0.6}
	results := a.Run(context.Background(), items, 1, nil)
	counts := [3][3]int{}
	for _, result := range results {
		i, err := strconv.Atoi(result.ID)
		if err != nil || len(result.Results) != 1 {
			log.Fatal("Unexpected audit result")
		}
		verdict := result.Results[0]
		col := 0
		switch verdict.Status {
		case model.Supported:
			if pairs[i].Label != 0 && counts[pairs[i].Label][0] == 0 {
				fmt.Printf("False support: row %d, gold %d, score %.2f\n", i, pairs[i].Label, verdict.Score)
			}
		case model.Unsupported:
			col = 1
		case model.Unreachable:
			col = 2
		default:
			log.Fatal("Unknown status")
		}
		counts[pairs[i].Label][col]++
	}
	fmt.Println("gold: supported / unsupported / unreachable")
	for label, name := range []string{"entailment", "contradiction", "neutral"} {
		fmt.Println(name, counts[label])
	}
}
