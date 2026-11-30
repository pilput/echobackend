package openrouter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"echobackend/config"
)

func TestListModels(t *testing.T) {
	var gotPath, gotAuth, gotReferer, gotTitle string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		gotReferer, gotTitle = r.Header.Get("HTTP-Referer"), r.Header.Get("X-Title")
		_, _ = w.Write([]byte(`{"data":[{"id":"a/b","name":"A B","context_length":4096,
			"pricing":{"prompt":"0.000001","completion":0},"architecture":{"output_modalities":["text"]}},
			{"id":"c/d"}]}`))
	}))
	defer srv.Close()

	c := NewClient(config.OpenRouterConfig{APIKey: "k", BaseURL: srv.URL + "/", HTTPReferer: "https://ref", Title: "t"})
	models, err := c.ListModels(context.Background())
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if gotPath != "/models" || gotAuth != "Bearer k" || gotReferer != "https://ref" || gotTitle != "t" {
		t.Fatalf("request: path %q auth %q referer %q title %q", gotPath, gotAuth, gotReferer, gotTitle)
	}
	if len(models) != 2 {
		t.Fatalf("got %d models", len(models))
	}
	m := models[0]
	if m.ID != "a/b" || m.Name != "A B" || m.ContextLength == nil || *m.ContextLength != 4096 ||
		m.Pricing == nil || m.Pricing.Prompt != "0.000001" || m.Pricing.Completion != "0" ||
		m.Architecture == nil || len(m.Architecture.OutputModalities) != 1 {
		t.Fatalf("model decoded wrong: %+v", m)
	}
	if models[1].ContextLength != nil || models[1].Pricing != nil || models[1].Architecture != nil {
		t.Fatalf("absent fields must stay nil: %+v", models[1])
	}
}

func TestListModelsErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer srv.Close()

	if _, err := NewClient(config.OpenRouterConfig{APIKey: "k", BaseURL: srv.URL}).ListModels(context.Background()); err == nil {
		t.Fatal("want error on non-2xx")
	}
	if _, err := NewClient(config.OpenRouterConfig{APIKey: " ", BaseURL: srv.URL}).ListModels(context.Background()); err == nil {
		t.Fatal("want error without API key")
	}
}
