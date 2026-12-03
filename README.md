# CiteProof

A citation auditor that checks reachability and looks for passage-level evidence.

The offline fixture audits four citations across two answers. Three URLs resolve, two citations support their claims, and the mean strict F1 for answers with gold sources is 0.50.

## Quickstart

Run the offline fixture to compare a supporting passage, an irrelevant source, and an unreachable link.

```sh
go run ./cmd/citeproof demo
```

Run `bash run.sh` for checks followed by the demo.

[Passage support scoring](internal/support/support.go) · [Citation audit fixtures](internal/audit/audit_test.go)

## Demo output

![Citation reachability, support judgments, and strict F1 on the local fixture](docs/images/demo.png)

## What it answers

For every citation in an AI-written answer:

1. **Is the link reachable?** Dead links, 404s and blocked pages are caught.
2. **Does the page back up the claim?** Not "does it mention the topic", but
   "does one passage of it cover what the answer says".

Then it rolls the results into numbers you can compare across models.

## Pipeline

```mermaid
flowchart TD
    A[answers.jsonl] --> B[For each citation]
    B --> C{Fetch page once per URL}
    C -- error or 4xx/5xx --> U[unreachable]
    C -- not text --> N[unsupported]
    C -- ok --> D[Strip HTML to text]
    D --> E[Slide a window over the page]
    E --> F[Best window covers X% of the claim's key words]
    F --> G{LLM judge on?}
    G -- no --> H{X >= threshold?}
    H -- yes --> S[supported]
    H -- no --> N
    G -- yes --> I{X >= 0.3?}
    I -- no --> N
    I -- yes --> J[Judge reads claim + window]
    J --> S
    J --> N
    S --> R[Per-answer precision, recall, strict F1]
    N --> R
    U --> R
    R --> T[Run summary]
```

## Try it in ten seconds

No internet or keys needed. The demo starts a tiny local web server and audits
two sample answers against it.

Output:

```
contract-deadline
  supported    score 1.00  /limitation-act
  unsupported  score 0.22  /renting
  unreachable  score 0.00  /repealed-statute     note: http 404
  precision 0.33  recall 1.00  strict F1 0.50
```

## Use it on your own answers

```bash
go run ./cmd/citeproof answers.jsonl
```

One answer per line:

```json
{
  "id": "q1",
  "model": "model-that-wrote-it",
  "citations": [
    {"url": "https://example.org/act", "claim": "Claims must be brought within six years."}
  ],
  "gold_urls": ["https://example.org/act"]
}
```

`model` and `gold_urls` are optional. Results go to `answers.audit.jsonl`, one
line per answer, with a verdict, score and the supporting passage for each
citation.

## The numbers

| Metric | Meaning |
|---|---|
| reachable rate | citations whose page loaded |
| supported rate | citations whose page backs the claim |
| precision | supported citations / all citations in an answer |
| recall | gold sources that were cited **and** supported / gold sources |
| strict F1 | harmonic mean of recall and a precision that only counts supported citations that are also gold sources |

Precision alone rewards an answer that cites one good link. Strict F1 also
punishes padding with irrelevant sources and missing the ones that matter.

## How often does word overlap imply support?

On the 56 human-labelled CommitmentBank validation pairs from SuperGLUE, the default lexical scorer marked 53 claims as supported. Only 22 of those 53 were entailed by their passage (41.5% precision). It found 22 of the 23 entailments (95.7% recall).

| Human label | Called supported | Called unsupported | Unreachable |
| --- | ---: | ---: | ---: |
| Entailment | 22 | 1 | 0 |
| Contradiction | 26 | 2 | 0 |
| Neutral | 5 | 0 | 0 |

Two false positives explain the tradeoff. In row 0, the passage questions whether Valence thought he was helping. The scorer treated that as evidence that he helped. In row 1, the passage asks whether to assume a shipment exists. The scorer treated that question as confirmation of a shipment. Both earned a lexical score of 1.00.

Run `go run ./examples/commitmentbank` to reproduce the table. The [benchmark](examples/commitmentbank/main.go) checks the dataset digest, serves each premise as a loopback page, and audits its hypothesis with one worker at the default threshold of 0.60. All 56 pages were reachable by construction. This isolates passage scoring from network failures. The small set measures English textual entailment. Legal citation accuracy and the optional model judge need their own evaluations. [CommitmentBank](https://github.com/mcdm/CommitmentBank) · [SuperGLUE dataset](https://huggingface.co/datasets/aps/super_glue)

## Judging with a model

```bash
export JUDGE_API_KEY=...        # or put it in .env
go run ./cmd/citeproof -judge -judge-model <model-id> answers.jsonl
```

The judge sees only the claim and the best passage. It is skipped when the
page shares almost no words with the claim. If an answer's `model` equals
`-judge-model`, the answer is flagged `self_graded` and the summary warns you,
because a model grading its own citations is not an audit.

## Flags

| Flag | Default | |
|---|---|---|
| `-out` | `<input>.audit.jsonl` | output path |
| `-workers` | 4 | answers audited in parallel |
| `-threshold` | 0.6 | lexical score for `supported` |
| `-timeout` | 15s | per request |
| `-allow-private` | off | allow loopback and private addresses |
| `-judge`, `-judge-base`, `-judge-model` | off | LLM judge, any OpenAI-compatible API |

## Safety

Citation URLs come from model output, so they are untrusted. citeproof only
fetches `http` and `https`, refuses loopback, private and link-local
addresses (also after redirects), stops after 5 redirects, and reads at most
2 MiB per page.

## Limits

- **The judge can be prompt-injected.** A page can contain text that tells the
  model to answer "supported". The passage is fenced and marked untrusted, which
  helps but does not make this safe. Treat `-judge` results on pages you do not
  control as advisory, and prefer a judge model from a different provider.
- Fetched pages are cached for the whole run (up to 2 MiB each), so a very large
  list of distinct URLs uses a lot of memory.
- Lexical support is word overlap. It cannot tell "within six years" from
  "after six years". Use `-judge` when that matters.
- JavaScript-rendered pages and PDFs are not read. PDFs are reported as
  `unsupported`, not `unreachable`.
- Treat lexical support as a screening signal. The CommitmentBank results above quantify its false positives.

## Layout

```
cmd/citeproof/      CLI and the demo command
internal/fetch/     safe downloader with a per-URL cache
internal/support/   HTML to text, window scoring
internal/judge/     optional LLM verdict
internal/audit/     per-citation verdicts, metrics, worker pool
internal/demo/      local pages and sample answers
```

```bash
go test -cover ./...
```

## Credit

The idea of auditing legal-QA citations for reachability and support comes
from the L-MARS research project. citeproof is an independent implementation
written from that description, not a port of its code.

[MIT licence](LICENSE)
