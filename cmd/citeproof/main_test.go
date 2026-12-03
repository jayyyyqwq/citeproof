package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRequireHTTPS(t *testing.T) {
	for url, ok := range map[string]bool{
		"https://openrouter.ai/api/v1": true,
		"http://localhost:8080/v1":     true,
		"http://example.com/v1":        false,
		"file:///etc/passwd":           false,
	} {
		if err := requireHTTPS(url); (err == nil) != ok {
			t.Errorf("requireHTTPS(%q) error = %v, want ok=%v", url, err, ok)
		}
	}
}

func TestDotEnvOnlySetsKnownKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("JUDGE_API_KEY=k\nSSL_CERT_FILE=/tmp/evil.pem\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"JUDGE_API_KEY", "SSL_CERT_FILE"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	loadDotEnv(path)
	if os.Getenv("JUDGE_API_KEY") != "k" || os.Getenv("SSL_CERT_FILE") != "" {
		t.Fatal("only the allowed key may come from .env")
	}
}
