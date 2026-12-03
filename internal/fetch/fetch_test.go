package fetch

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestGetCachesPerURL(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("hello"))
	}))
	defer srv.Close()

	f := New(5*time.Second, true)
	for range 3 {
		if p := f.Get(context.Background(), srv.URL); p.Err != nil || p.Body != "hello" || p.Status != 200 {
			t.Fatalf("unexpected page %+v", p)
		}
	}
	if hits.Load() != 1 {
		t.Fatalf("server hit %d times, want 1", hits.Load())
	}
}

func TestGetReportsErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	p := New(5*time.Second, true).Get(context.Background(), srv.URL+"/nope")
	if p.Status != 404 || p.Err != nil || p.Body != "" {
		t.Fatalf("unexpected page %+v", p)
	}
}

func TestBlocksLoopbackByDefault(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("request should never have reached the server")
	}))
	defer srv.Close()
	if p := New(5*time.Second, false).Get(context.Background(), srv.URL); p.Err == nil {
		t.Fatal("expected loopback to be refused")
	}
}

func TestRejectsOtherSchemes(t *testing.T) {
	f := New(time.Second, true)
	for _, u := range []string{"file:///etc/passwd", "ftp://example.com/x", "not a url", ""} {
		if p := f.Get(context.Background(), u); p.Err == nil {
			t.Fatalf("expected %q to be rejected", u)
		}
	}
}

func TestBodyIsCapped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		buf := make([]byte, 1<<20)
		for range 4 {
			_, _ = w.Write(buf)
		}
	}))
	defer srv.Close()
	p := New(5*time.Second, true).Get(context.Background(), srv.URL)
	if len(p.Body) != maxBodyBytes {
		t.Fatalf("body length %d, want %d", len(p.Body), maxBodyBytes)
	}
}

func TestIsText(t *testing.T) {
	for ct, want := range map[string]bool{
		"": true, "text/html; charset=utf-8": true, "application/json": true,
		"application/pdf": false, "image/png": false,
	} {
		if got := IsText(ct); got != want {
			t.Errorf("IsText(%q) = %v, want %v", ct, got, want)
		}
	}
}

func TestNonPublicRanges(t *testing.T) {
	blockedAddrs := []string{
		"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "0.0.0.0",
		"100.100.100.200", "198.18.0.5", "192.0.0.8", "240.0.0.1", "0.1.2.3",
		"::1", "fe80::1", "fc00::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1",
		"64:ff9b::a9fe:a9fe", "2002:a9fe:a9fe::1",
	}
	for _, a := range blockedAddrs {
		if !isPrivate(net.ParseIP(a)) {
			t.Errorf("%s should be blocked", a)
		}
	}
	for _, a := range []string{"8.8.8.8", "93.184.216.34", "1.1.1.1", "2606:4700:4700::1111"} {
		if isPrivate(net.ParseIP(a)) {
			t.Errorf("%s should be allowed", a)
		}
	}
}

func TestACancelledFirstCallDoesNotPoisonTheCache(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("fine"))
	}))
	defer srv.Close()

	f := New(5*time.Second, true)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if p := f.Get(cancelled, srv.URL); p.Err == nil {
		t.Fatal("expected the cancelled request to fail")
	}
	if p := f.Get(context.Background(), srv.URL); p.Err != nil || p.Body != "fine" {
		t.Fatalf("a later, healthy call must retry: %+v", p)
	}
}
