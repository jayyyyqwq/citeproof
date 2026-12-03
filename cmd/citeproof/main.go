// Command citeproof audits the sources an AI answer cites: are they reachable,
// and do they actually support the claim they are cited for?
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/jayyyyqwq/citeproof/internal/audit"
	"github.com/jayyyyqwq/citeproof/internal/demo"
	"github.com/jayyyyqwq/citeproof/internal/fetch"
	"github.com/jayyyyqwq/citeproof/internal/judge"
	"github.com/jayyyyqwq/citeproof/internal/model"
)

const usage = `usage:
  citeproof demo                      audit built-in sample answers (offline)
  citeproof [flags] answers.jsonl     audit your own answers
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "citeproof:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	loadDotEnv(".env")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if len(args) == 1 && args[0] == "demo" {
		return runDemo(ctx)
	}

	fs := flag.NewFlagSet("citeproof", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage); fs.PrintDefaults() }
	var (
		outPath      = fs.String("out", "", "output JSONL path (default: <input>.audit.jsonl)")
		workers      = fs.Int("workers", 4, "answers audited in parallel")
		threshold    = fs.Float64("threshold", 0.6, "lexical score needed to call a citation supported")
		timeout      = fs.Duration("timeout", 15*time.Second, "per-request timeout")
		allowPrivate = fs.Bool("allow-private", false, "allow fetching loopback and private addresses")
		useJudge     = fs.Bool("judge", false, "let an LLM decide support (needs JUDGE_API_KEY)")
		judgeBase    = fs.String("judge-base", "https://openrouter.ai/api/v1", "OpenAI-compatible base URL")
		judgeModel   = fs.String("judge-model", "mistralai/mistral-7b-instruct:free", "judge model id")
	)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return errors.New("expected exactly one input file")
	}
	if *workers < 1 || *threshold <= 0 || *threshold > 1 {
		return errors.New("-workers must be >= 1 and -threshold in (0, 1]")
	}

	items, err := readItems(fs.Arg(0))
	if err != nil {
		return err
	}
	a := &audit.Auditor{Fetcher: fetch.New(*timeout, *allowPrivate), Threshold: *threshold}
	if *useJudge {
		if err := requireHTTPS(*judgeBase); err != nil {
			return err
		}
		key := os.Getenv("JUDGE_API_KEY")
		if key == "" {
			return errors.New("-judge needs JUDGE_API_KEY in the environment or .env")
		}
		a.Judge = &judge.LLM{HTTP: &http.Client{Timeout: 3 * *timeout}, BaseURL: *judgeBase, Model: *judgeModel, APIKey: key}
		a.JudgeModel = *judgeModel
	}

	results := a.Run(ctx, items, *workers, func(done, total int) {
		fmt.Fprintf(os.Stderr, "\raudited %d/%d", done, total)
	})
	fmt.Fprintln(os.Stderr)
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("interrupted: %w", err)
	}

	if *outPath == "" {
		*outPath = strings.TrimSuffix(fs.Arg(0), ".jsonl") + ".audit.jsonl"
	}
	if err := writeResults(*outPath, results); err != nil {
		return err
	}
	printSummary(audit.Summarize(results))
	fmt.Println("wrote", *outPath)
	return nil
}

func runDemo(ctx context.Context) error {
	_, items, stop := demo.Start()
	defer stop()
	a := &audit.Auditor{Fetcher: fetch.New(5*time.Second, true), Threshold: 0.6}
	results := a.Run(ctx, items, 2, nil)
	for _, r := range results {
		fmt.Printf("\n%s\n", r.ID)
		for _, c := range r.Results {
			fmt.Printf("  %-12s score %.2f  %s\n", c.Status, c.Score, trimHost(c.URL))
			fmt.Printf("               claim: %s\n", c.Claim)
			if c.Reason != "" {
				fmt.Printf("               note:  %s\n", c.Reason)
			}
		}
		fmt.Printf("  precision %.2f", r.Precision)
		if r.StrictF1 != nil {
			fmt.Printf("  recall %.2f  strict F1 %.2f", *r.Recall, *r.StrictF1)
		}
		fmt.Println()
	}
	fmt.Println()
	printSummary(audit.Summarize(results))
	return nil
}

func trimHost(u string) string {
	if i := strings.Index(u, "://"); i >= 0 {
		if j := strings.Index(u[i+3:], "/"); j >= 0 {
			return u[i+3+j:]
		}
	}
	return u
}

func printSummary(s model.Summary) {
	fmt.Printf("%d answers, %d citations\n", s.Items, s.Citations)
	fmt.Printf("  reachable   %d (%.0f%%)\n", s.Reachable, 100*s.ReachableRate)
	fmt.Printf("  supported   %d (%.0f%%)\n", s.Supported, 100*s.SupportedRate)
	if s.MeanStrictF1 != nil {
		fmt.Printf("  mean strict F1 (answers with gold sources): %.2f\n", *s.MeanStrictF1)
	}
	if s.SelfGradedRuns > 0 {
		fmt.Printf("  warning: %d answers were judged by the model that wrote them\n", s.SelfGradedRuns)
	}
}

func readItems(path string) ([]model.Item, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var out []model.Item
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4<<20)
	for line := 1; sc.Scan(); line++ {
		text := strings.TrimSpace(sc.Text())
		if text == "" {
			continue
		}
		var it model.Item
		if err := json.Unmarshal([]byte(text), &it); err != nil {
			return nil, fmt.Errorf("%s line %d: %w", path, line, err)
		}
		if it.ID == "" {
			it.ID = fmt.Sprintf("line-%d", line)
		}
		out = append(out, it)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s contains no answers", path)
	}
	return out, nil
}

func writeResults(path string, results []model.ItemResult) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, r := range results {
		if err := enc.Encode(r); err != nil {
			f.Close()
			return err
		}
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// requireHTTPS refuses to send an API key over plain http, except to this machine.
func requireHTTPS(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return fmt.Errorf("invalid base url %q", raw)
	}
	if u.Scheme == "https" {
		return nil
	}
	if host := u.Hostname(); u.Scheme == "http" && (host == "localhost" || host == "127.0.0.1" || host == "::1") {
		return nil
	}
	return fmt.Errorf("base url %q must use https (plain http is only allowed for localhost)", raw)
}

// dotEnvKeys are the only variables a .env file may set, so a planted .env cannot
// redirect traffic through HTTPS_PROXY or swap the trusted certificates.
var dotEnvKeys = map[string]bool{"JUDGE_API_KEY": true}

// loadDotEnv sets the allowed variables from a simple KEY=VALUE file without
// overriding anything already in the environment. A missing file is fine.
func loadDotEnv(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		key, val, ok := strings.Cut(line, "=")
		if line == "" || strings.HasPrefix(line, "#") || !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		if _, set := os.LookupEnv(key); !set && dotEnvKeys[key] {
			os.Setenv(key, val)
		}
	}
}
