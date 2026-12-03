// Package fetch downloads cited pages safely and only once per URL.
package fetch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"
)

const maxBodyBytes = 2 << 20 // 2 MiB is plenty for the text of a page

// Page is what came back for one URL.
type Page struct {
	Status      int
	ContentType string
	Body        string
	Err         error
}

// Fetcher downloads each URL at most once, however many citations share it.
type Fetcher struct {
	client  *http.Client
	mu      sync.Mutex
	entries map[string]*entry
}

type entry struct {
	once sync.Once
	page Page
}

// New builds a Fetcher. Unless allowPrivate is set, connections to loopback,
// private, link-local and unspecified addresses are refused, so a crafted
// citation URL cannot probe the machine or network running the audit.
func New(timeout time.Duration, allowPrivate bool) *Fetcher {
	dialer := &net.Dialer{Timeout: timeout}
	if !allowPrivate {
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			if ip := net.ParseIP(host); ip == nil || isPrivate(ip) {
				return errors.New("refusing to connect to a non-public address")
			}
			return nil
		}
	}
	return &Fetcher{
		client: &http.Client{
			Timeout:   timeout,
			Transport: &http.Transport{DialContext: dialer.DialContext, Proxy: nil},
			CheckRedirect: func(_ *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("stopped after 5 redirects")
				}
				return nil
			},
		},
		entries: make(map[string]*entry),
	}
}

// blocked are ranges the standard helpers do not cover: carrier-grade NAT (where
// some cloud metadata services live), benchmarking and reserved space, and the
// IPv6 forms that wrap an IPv4 address (NAT64 and 6to4).
var blocked = func() []netip.Prefix {
	var out []netip.Prefix
	for _, p := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4",
		"64:ff9b::/96", "64:ff9b:1::/48", "2002::/16", "fc00::/7",
	} {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

func isPrivate(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsUnspecified() || addr.IsMulticast() {
		return true
	}
	for _, p := range blocked {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// Get returns the page for rawURL. Repeat calls reuse the first result.
func (f *Fetcher) Get(ctx context.Context, rawURL string) Page {
	f.mu.Lock()
	e, ok := f.entries[rawURL]
	if !ok {
		e = &entry{}
		f.entries[rawURL] = e
	}
	f.mu.Unlock()

	e.once.Do(func() { e.page = f.download(ctx, rawURL) })
	if e.page.Err != nil && ctx.Err() != nil {
		// The first caller was cancelled; do not let that failure stick to the URL.
		f.mu.Lock()
		if f.entries[rawURL] == e {
			delete(f.entries, rawURL)
		}
		f.mu.Unlock()
	}
	return e.page
}

func (f *Fetcher) download(ctx context.Context, rawURL string) Page {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Page{Err: fmt.Errorf("not an http(s) url: %q", rawURL)}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Page{Err: err}
	}
	req.Header.Set("User-Agent", "citeproof/0.1 (+https://github.com/jayyyyqwq/citeproof)")
	req.Header.Set("Accept", "text/html,text/plain,application/json;q=0.9,*/*;q=0.1")

	resp, err := f.client.Do(req)
	if err != nil {
		return Page{Err: err}
	}
	defer resp.Body.Close()

	page := Page{Status: resp.StatusCode, ContentType: resp.Header.Get("Content-Type")}
	if resp.StatusCode >= 400 {
		return page
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		page.Err = err
		return page
	}
	page.Body = string(body)
	return page
}

// IsText reports whether a content type is something we can read as text.
func IsText(contentType string) bool {
	ct := strings.ToLower(contentType)
	return ct == "" || strings.HasPrefix(ct, "text/") ||
		strings.Contains(ct, "json") || strings.Contains(ct, "xml")
}
