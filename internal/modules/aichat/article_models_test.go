package aichat

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"echobackend/internal/platform/openrouter"
)

// decodeModels parses an OpenRouter GET /models body, as the client does.
func decodeModels(t *testing.T, body string) []openrouter.Model {
	t.Helper()
	var payload struct {
		Data []openrouter.Model `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return payload.Data
}

func TestMapAIModels(t *testing.T) {
	raw := decodeModels(t, `{"data":[
		{"id":"openai/gpt-4o","name":"OpenAI: GPT-4o","context_length":128000,
		 "pricing":{"prompt":"0.0000025","completion":"0.00001"},
		 "architecture":{"input_modalities":["text","image"],"output_modalities":["text"]}},
		{"id":"img/maker","name":"Image Maker","pricing":{"prompt":"0","completion":"0"},
		 "architecture":{"output_modalities":["image"]}},
		{"id":"mixed/out","name":"mixed","architecture":{"output_modalities":["image","text"]}},
		{"id":"no/arch","name":"","pricing":{"prompt":"0.000001","completion":"0.000002"}},
		{"id":"no/modalities","name":"Beta","architecture":{"modality":"text->text"},"pricing":{"prompt":0,"completion":"0.0"}},
		{"id":"cheap/model:free","name":"alpha","pricing":{"prompt":"0.1","completion":"0.1"}},
		{"id":"openrouter/free","name":"Zeta router","pricing":{"prompt":"-1","completion":"-1"}}
	]}`)

	got := mapAIModels(raw)

	wantOrder := []string{"cheap/model:free", "no/modalities", "mixed/out", "no/arch", "openai/gpt-4o", "openrouter/free"}
	if len(got) != len(wantOrder) {
		t.Fatalf("got %d models, want %d: %+v", len(got), len(wantOrder), got)
	}
	byID := map[string]AIModel{}
	for i, m := range got {
		if m.ID != wantOrder[i] {
			t.Fatalf("order[%d] = %q, want %q (full: %+v)", i, m.ID, wantOrder[i], got)
		}
		byID[m.ID] = m
	}

	gpt := byID["openai/gpt-4o"]
	if gpt.Name != "OpenAI: GPT-4o" || gpt.ContextLength == nil || *gpt.ContextLength != 128000 ||
		gpt.Pricing != (AIModelPricing{Prompt: "0.0000025", Completion: "0.00001"}) || gpt.IsFree {
		t.Fatalf("gpt-4o mapped wrong: %+v", gpt)
	}
	if m := byID["no/arch"]; m.Name != "no/arch" || m.ContextLength != nil || m.IsFree {
		t.Fatalf("name fallback / null context_length wrong: %+v", m)
	}
	if m := byID["no/modalities"]; !m.IsFree || m.Pricing.Prompt != "0" || m.Pricing.Completion != "0.0" {
		t.Fatalf("zero-priced model must be free: %+v", m)
	}
	if m := byID["mixed/out"]; m.Pricing != (AIModelPricing{Prompt: "0", Completion: "0"}) || !m.IsFree {
		t.Fatalf("absent pricing must be \"0\"/\"0\" (and free): %+v", m)
	}
	if !byID["cheap/model:free"].IsFree || !byID["openrouter/free"].IsFree {
		t.Fatal(":free suffix and openrouter/free must be free regardless of price")
	}

	js, _ := json.Marshal(byID["no/arch"])
	if want := `{"id":"no/arch","name":"no/arch","context_length":null,"pricing":{"prompt":"0.000001","completion":"0.000002"},"is_free":false}`; string(js) != want {
		t.Fatalf("json = %s, want %s", js, want)
	}
}

func TestMapAIModelsEmptyIsNonNil(t *testing.T) {
	if got := mapAIModels(nil); got == nil || len(got) != 0 {
		t.Fatalf("got %#v, want empty non-nil slice", got)
	}
}

func TestIsFreeModel(t *testing.T) {
	cases := []struct {
		id      string
		pricing AIModelPricing
		want    bool
	}{
		{"openrouter/free", AIModelPricing{"1", "1"}, true},
		{"a/b:free", AIModelPricing{"1", "1"}, true},
		{"a/b", AIModelPricing{"0", "0"}, true},
		{"a/b", AIModelPricing{"0.000", "0e0"}, true},
		{"a/b", AIModelPricing{"0", "0.00001"}, false},
		{"a/b", AIModelPricing{"abc", "0"}, false},
		{"a/b:freebie", AIModelPricing{"1", "1"}, false},
	}
	for _, tc := range cases {
		if got := isFreeModel(tc.id, tc.pricing); got != tc.want {
			t.Errorf("isFreeModel(%q, %+v) = %v, want %v", tc.id, tc.pricing, got, tc.want)
		}
	}
}

func TestModelCatalogCachesAndServesStale(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	calls := 0
	var fail bool
	catalog := newModelCatalog(func(ctx context.Context) ([]openrouter.Model, error) {
		calls++
		if fail {
			return nil, errors.New("upstream down")
		}
		return []openrouter.Model{{ID: "m/" + string(rune('a'+calls-1))}}, nil
	})
	catalog.now = func() time.Time { return now }

	first, err := catalog.Models(context.Background())
	if err != nil || len(first) != 1 || first[0].ID != "m/a" || calls != 1 {
		t.Fatalf("first: %+v %v calls=%d", first, err, calls)
	}

	now = now.Add(59 * time.Minute)
	if got, _ := catalog.Models(context.Background()); got[0].ID != "m/a" || calls != 1 {
		t.Fatalf("within TTL must hit cache: %+v calls=%d", got, calls)
	}

	now = now.Add(2 * time.Minute)
	if got, _ := catalog.Models(context.Background()); got[0].ID != "m/b" || calls != 2 {
		t.Fatalf("after TTL must refresh: %+v calls=%d", got, calls)
	}

	now = now.Add(2 * time.Hour)
	fail = true
	got, err := catalog.Models(context.Background())
	if err != nil || got[0].ID != "m/b" || calls != 3 {
		t.Fatalf("failed refresh must serve stale list: %+v %v calls=%d", got, err, calls)
	}
}

func TestModelCatalogFailsWithoutList(t *testing.T) {
	catalog := newModelCatalog(func(ctx context.Context) ([]openrouter.Model, error) {
		return nil, errors.New("upstream down")
	})
	if got, err := catalog.Models(context.Background()); err == nil || got != nil {
		t.Fatalf("got %+v %v, want error and no list", got, err)
	}
}

func TestArticleGeneration_ListModels(t *testing.T) {
	openRouter := &mockOpenRouterService{
		listModelsFn: func(ctx context.Context) ([]openrouter.Model, error) {
			return nil, errors.New("dial tcp: refused")
		},
	}
	svc := NewArticleGenerationService(openRouter, aiTestConfig())
	if _, err := svc.ListModels(context.Background()); !errors.Is(err, ErrAIModelsFetchFailed) {
		t.Fatalf("err = %v, want ErrAIModelsFetchFailed", err)
	}
	if svc.DefaultModel() != "test-model" {
		t.Fatalf("DefaultModel() = %q", svc.DefaultModel())
	}

	unavailable := NewArticleGenerationService(nil, aiTestConfig())
	if _, err := unavailable.ListModels(context.Background()); !errors.Is(err, ErrAIArticleGenerationUnavailable) {
		t.Fatalf("err = %v, want ErrAIArticleGenerationUnavailable", err)
	}
}

func TestArticleGeneration_UsesRequestedModel(t *testing.T) {
	var gotModel string
	openRouter := &mockOpenRouterService{
		generateStreamFn: func(ctx context.Context, messages []openrouter.Message, model *string, temperature float64, maxTokens int) (<-chan openrouter.Delta, <-chan openrouter.Usage, <-chan error) {
			gotModel = *model
			return fakeArticleStream([]string{"x"}, nil)
		},
	}
	svc := NewArticleGenerationService(openRouter, aiTestConfig())
	chunks, complete, errCh, err := svc.GenerateArticleStream(context.Background(), &GenerateArticleRequest{Prompt: "abc", Model: " openai/gpt-4o "})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	_, article, streamErr := drainArticle(t, chunks, complete, errCh)
	if streamErr != nil || gotModel != "openai/gpt-4o" || article.Model != "openai/gpt-4o" {
		t.Fatalf("model sent %q, reported %+v, err %v; want openai/gpt-4o", gotModel, article, streamErr)
	}
}
