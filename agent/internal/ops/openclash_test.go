package ops

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

type providerTransport func(*http.Request) (*http.Response, error)

func (f providerTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOpenClashProvider(t *testing.T) {
	transport := providerTransport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		if r.Method != "GET" || r.URL.Path != "/providers/rules" {
			t.Error(r.URL)
		}
		http.ServeFile(w, r, "../../testdata/openclash/mihomo-providers-rules.json")
		return w.Result(), nil
	})
	p, err := FetchMihomoRuleProviders(t.Context(), MihomoClientConfig{BaseURL: "http://example.com", HTTPClient: &http.Client{Transport: transport}})
	if err != nil || len(p) != 1 || p[0].VehicleType != "HTTP" || p[0].Format != "TextRule" || p[0].SourceHost != "" {
		t.Fatalf("unexpected rule provider count %d or metadata, error %v", len(p), err)
	}
	if providerHost("https://example.com:8443/list?token=fake") != "example.com" || providerHost("file:///example") != "" {
		t.Fatal("invalid source")
	}
}
