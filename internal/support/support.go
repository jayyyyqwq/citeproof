// Package support measures how well a page backs up a claim.
package support

import (
	"html"
	"regexp"
	"strings"
	"unicode"
)

var (
	dropBlocks = regexp.MustCompile(`(?is)<(script|style|noscript|svg)\b.*?</(script|style|noscript|svg)>|<!--.*?-->`)
	tags       = regexp.MustCompile(`(?s)<[^>]*>`)
)

// ExtractText turns an HTML page into plain readable text.
func ExtractText(raw string) string {
	s := dropBlocks.ReplaceAllString(raw, " ")
	s = tags.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(s), " ")
}

var stopwords = func() map[string]struct{} {
	m := map[string]struct{}{}
	for _, w := range strings.Fields(`a an and are as at be been but by can could did do does for from had has have
		he her his how if in into is it its may might more most must no not of on or our shall she should so such
		than that the their them then there these they this those to under was we were what when where which who
		will with would you your`) {
		m[w] = struct{}{}
	}
	return m
}()

// norm lowercases a word and strips surrounding punctuation.
func norm(w string) string {
	return strings.ToLower(strings.TrimFunc(w, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}))
}

// ContentTokens are the distinctive words of s: no stopwords, no 1-letter words.
func ContentTokens(s string) []string {
	var out []string
	for _, w := range strings.Fields(s) {
		n := norm(w)
		if _, stop := stopwords[n]; len(n) > 1 && !stop {
			out = append(out, n)
		}
	}
	return out
}

// Score finds the stretch of page that covers the most distinctive words of
// claim. It returns the covered fraction in [0, 1] and that stretch of text.
// Looking at a window, not the whole page, stops a long page from "supporting"
// anything just because it contains the words somewhere.
func Score(claim, page string) (float64, string) {
	want := map[string]struct{}{}
	for _, t := range ContentTokens(claim) {
		want[t] = struct{}{}
	}
	words := strings.Fields(page)
	if len(want) == 0 || len(words) == 0 {
		return 0, ""
	}

	size := max(len(want)*4, 30)
	norms := make([]string, len(words))
	for i, w := range words {
		norms[i] = norm(w)
	}

	counts := map[string]int{}
	covered, bestCovered, bestStart := 0, 0, 0
	for end := 0; end < len(words); end++ {
		if _, ok := want[norms[end]]; ok {
			if counts[norms[end]]++; counts[norms[end]] == 1 {
				covered++
			}
		}
		if start := end - size; start >= 0 {
			if _, ok := want[norms[start]]; ok {
				if counts[norms[start]]--; counts[norms[start]] == 0 {
					covered--
				}
			}
		}
		if covered > bestCovered {
			bestCovered, bestStart = covered, max(0, end-size+1)
		}
	}
	stop := min(len(words), bestStart+size)
	return float64(bestCovered) / float64(len(want)), strings.Join(words[bestStart:stop], " ")
}
