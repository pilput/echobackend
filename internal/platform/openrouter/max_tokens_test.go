package openrouter

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"echobackend/config"
)

func TestGenerateStreamMaxTokens(t *testing.T) {
	for _, tc := range []struct {
		maxTokens int
		want      any
	}{{0, nil}, {8000, float64(8000)}} {
		bodies := make(chan map[string]any, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			bodies <- body
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		}))
		c := NewClient(config.OpenRouterConfig{APIKey: "k", BaseURL: srv.URL, DefaultModel: "m"})
		deltas, _, errCh := c.GenerateStream(context.Background(), nil, nil, 0.7, tc.maxTokens)
		for range deltas {
			t.Error("unexpected delta")
		}
		if err := <-errCh; err != nil {
			t.Fatal(err)
		}
		if got := (<-bodies)["max_tokens"]; got != tc.want {
			t.Errorf("max_tokens = %v, want %v", got, tc.want)
		}
		srv.Close()
	}
}
