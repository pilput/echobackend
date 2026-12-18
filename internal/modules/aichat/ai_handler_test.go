package aichat

import (
	"context"
	"echobackend/pkg/response"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
)

// mockArticleService: a nil generateFn or listModelsFn panics on call,
// doubling as a "service must not be called" assertion. defaultModel defaults
// to "test-model".
type mockArticleService struct {
	available    bool
	defaultModel string
	generateFn   func(ctx context.Context, req *GenerateArticleRequest) (<-chan string, <-chan GeneratedArticle, <-chan error, error)
	listModelsFn func(ctx context.Context) ([]AIModel, error)
}

func (m *mockArticleService) Available() bool { return m.available }

func (m *mockArticleService) DefaultModel() string {
	if m.defaultModel == "" {
		return "test-model"
	}
	return m.defaultModel
}

func (m *mockArticleService) ListModels(ctx context.Context) ([]AIModel, error) {
	return m.listModelsFn(ctx)
}

// stubModels returns a listModelsFn serving the given model ids.
func stubModels(ids ...string) func(ctx context.Context) ([]AIModel, error) {
	return func(ctx context.Context) ([]AIModel, error) {
		out := make([]AIModel, 0, len(ids))
		for _, id := range ids {
			out = append(out, AIModel{ID: id, Name: id, Pricing: AIModelPricing{Prompt: "0", Completion: "0"}, IsFree: true})
		}
		return out, nil
	}
}

func (m *mockArticleService) GenerateArticleStream(ctx context.Context, req *GenerateArticleRequest) (<-chan string, <-chan GeneratedArticle, <-chan error, error) {
	return m.generateFn(ctx, req)
}

func articleStreamWith(chunks []string, streamErr error, done *GeneratedArticle) (<-chan string, <-chan GeneratedArticle, <-chan error) {
	chunkCh := make(chan string, len(chunks))
	for _, c := range chunks {
		chunkCh <- c
	}
	close(chunkCh)
	complete := make(chan GeneratedArticle, 1)
	errCh := make(chan error, 1)
	if streamErr != nil {
		errCh <- streamErr
	} else if done != nil {
		complete <- *done
	}
	close(complete)
	close(errCh)
	return chunkCh, complete, errCh
}

const generateArticlePath = "/api/ai/generate-article"

func serveAIRoute(t *testing.T, svc *mockArticleService, body, actorID string) (int, string, response.APIResponse) {
	t.Helper()
	h := NewAIHandler(svc)
	rec := serveRoute(t, func(e *echo.Echo) {
		e.POST(generateArticlePath, h.GenerateArticle)
	}, http.MethodPost, generateArticlePath, body, actorID)
	raw := rec.Body.String()
	var out response.APIResponse
	_ = json.Unmarshal([]byte(raw), &out)
	return rec.Code, raw, out
}

func assertInOrder(t *testing.T, raw string, want []string) {
	t.Helper()
	pos := 0
	for _, w := range want {
		i := strings.Index(raw[pos:], w)
		if i < 0 {
			t.Fatalf("missing %q after offset %d in stream:\n%s", w, pos, raw)
		}
		pos += i + len(w)
	}
}

func TestGenerateArticleStreamsChunksThenComplete(t *testing.T) {
	var gotReq GenerateArticleRequest
	svc := &mockArticleService{
		available:    true,
		listModelsFn: stubModels("other/model", "picked/model"),
		generateFn: func(ctx context.Context, req *GenerateArticleRequest) (<-chan string, <-chan GeneratedArticle, <-chan error, error) {
			gotReq = *req
			chunks, complete, errCh := articleStreamWith([]string{"<h1>A</h1>", "<p>b</p>"}, nil, &GeneratedArticle{Content: "<h1>A</h1><p>b</p>", Model: "test-model"})
			return chunks, complete, errCh, nil
		},
	}
	status, raw, _ := serveAIRoute(t, svc, `{"prompt":"  Go generics  ","tone":"casual","title":"  T  ","model":"  picked/model  "}`, "user-1")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", status, raw)
	}
	want := "data: {\"data\":\"\\u003ch1\\u003eA\\u003c/h1\\u003e\",\"type\":\"ai_chunk\"}\n\n" +
		"data: {\"data\":\"\\u003cp\\u003eb\\u003c/p\\u003e\",\"type\":\"ai_chunk\"}\n\n" +
		"data: {\"data\":{\"content\":\"\\u003ch1\\u003eA\\u003c/h1\\u003e\\u003cp\\u003eb\\u003c/p\\u003e\",\"model\":\"test-model\"},\"type\":\"ai_complete\"}\n\n" +
		"data: [DONE]\n\n"
	if raw != want {
		t.Fatalf("stream mismatch:\ngot:\n%s\nwant:\n%s", raw, want)
	}
	if gotReq.Prompt != "Go generics" || gotReq.Title != "T" || gotReq.Tone != "casual" || gotReq.Model != "picked/model" {
		t.Fatalf("request not trimmed/bound: %+v", gotReq)
	}
}

func TestGenerateArticleStreamEndsWithDoneAfterError(t *testing.T) {
	svc := &mockArticleService{
		available: true,
		generateFn: func(ctx context.Context, req *GenerateArticleRequest) (<-chan string, <-chan GeneratedArticle, <-chan error, error) {
			chunks, complete, errCh := articleStreamWith([]string{"x"}, errors.New(`OpenRouter API error: 429 {"error":{"message":"Rate limited"}}`), nil)
			return chunks, complete, errCh, nil
		},
	}
	status, raw, _ := serveAIRoute(t, svc, `{"prompt":"abc"}`, "user-1")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", status, raw)
	}
	assertInOrder(t, raw, []string{`"type":"ai_chunk"`, `{"data":"AI generation failed. Please try again later.","type":"error"}`, "data: [DONE]\n\n"})
	if !strings.HasSuffix(raw, "data: [DONE]\n\n") || strings.Contains(raw, "ai_complete") {
		t.Fatalf("stream must end with [DONE] and carry no ai_complete:\n%s", raw)
	}
}

func TestGenerateArticleUnavailableIs503(t *testing.T) {
	status, _, out := serveAIRoute(t, &mockArticleService{available: false}, `{"prompt":"abc"}`, "user-1")
	if status != http.StatusServiceUnavailable || out.Success || out.Message != "AI article generation is not available" {
		t.Fatalf("got %d %+v, want 503 unavailable", status, out)
	}
}

func TestGenerateArticleRejectsInvalidBody(t *testing.T) {
	cases := []struct{ name, body string }{
		{"missing prompt", `{}`},
		{"short prompt after trim", `{"prompt":"  ab  "}`},
		{"long prompt", `{"prompt":"` + strings.Repeat("a", 2001) + `"}`},
		{"bad tone", `{"prompt":"abc","tone":"angry"}`},
		{"bad length", `{"prompt":"abc","length":"huge"}`},
		{"long title", `{"prompt":"abc","title":"` + strings.Repeat("t", 201) + `"}`},
		{"long model", `{"prompt":"abc","model":"` + strings.Repeat("m", 201) + `"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, _, out := serveAIRoute(t, &mockArticleService{available: true}, tc.body, "user-1")
			if status != http.StatusUnprocessableEntity || out.Message != "Validation failed" {
				t.Fatalf("got %d %q, want 422 (and no service call)", status, out.Message)
			}
		})
	}
}

func TestGenerateArticleRejectsMalformedJSON(t *testing.T) {
	status, _, out := serveAIRoute(t, &mockArticleService{available: true}, `{"prompt":`, "user-1")
	if status != http.StatusBadRequest || out.Success {
		t.Fatalf("got %d %+v, want 400", status, out)
	}
}

func TestGenerateArticleRequiresUser(t *testing.T) {
	status, _, out := serveAIRoute(t, &mockArticleService{available: true}, `{"prompt":"abc"}`, "")
	if status != http.StatusUnauthorized || out.Message != "User not authenticated" {
		t.Fatalf("got %d %q, want 401", status, out.Message)
	}
}

func TestGenerateArticleRejectsUnknownModel(t *testing.T) {
	svc := &mockArticleService{available: true, listModelsFn: stubModels("openai/gpt-4o")}
	status, _, out := serveAIRoute(t, svc, `{"prompt":"abc","model":"nope/missing"}`, "user-1")
	if status != http.StatusBadRequest || out.Success || out.Message != "Invalid model" || out.Error != "model is not available" {
		t.Fatalf("got %d %+v, want 400 Invalid model (and no generate call)", status, out)
	}
}

func TestGenerateArticleModelListFailureIs502(t *testing.T) {
	svc := &mockArticleService{
		available: true,
		listModelsFn: func(ctx context.Context) ([]AIModel, error) {
			return nil, ErrAIModelsFetchFailed
		},
	}
	status, _, out := serveAIRoute(t, svc, `{"prompt":"abc","model":"openai/gpt-4o"}`, "user-1")
	if status != http.StatusBadGateway || out.Success || out.Message != "Failed to fetch AI models" {
		t.Fatalf("got %d %+v, want 502", status, out)
	}
}

func TestGenerateArticleModelSkipsListForDefaultOrBlank(t *testing.T) {
	cases := []struct{ name, body, wantModel string }{
		{"absent", `{"prompt":"abc"}`, ""},
		{"whitespace", `{"prompt":"abc","model":"   "}`, ""},
		{"default", `{"prompt":"abc","model":" test-model "}`, "test-model"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotModel string
			svc := &mockArticleService{
				available: true, // listModelsFn nil: listing must not happen
				generateFn: func(ctx context.Context, req *GenerateArticleRequest) (<-chan string, <-chan GeneratedArticle, <-chan error, error) {
					gotModel = req.Model
					chunks, complete, errCh := articleStreamWith(nil, nil, &GeneratedArticle{Content: "x", Model: "test-model"})
					return chunks, complete, errCh, nil
				},
			}
			status, raw, _ := serveAIRoute(t, svc, tc.body, "user-1")
			if status != http.StatusOK || gotModel != tc.wantModel {
				t.Fatalf("got %d model %q, want 200 %q; body %s", status, gotModel, tc.wantModel, raw)
			}
		})
	}
}

func TestGenerateArticleUnavailableBeforeModelCheck(t *testing.T) {
	status, _, out := serveAIRoute(t, &mockArticleService{available: false}, `{"prompt":"abc","model":"x/y"}`, "user-1")
	if status != http.StatusServiceUnavailable || out.Message != "AI article generation is not available" {
		t.Fatalf("got %d %+v, want 503", status, out)
	}
}

const listModelsPath = "/api/ai/models"

func serveModelsRoute(t *testing.T, svc *mockArticleService, actorID string) (int, string) {
	t.Helper()
	h := NewAIHandler(svc)
	rec := serveRoute(t, func(e *echo.Echo) {
		e.GET(listModelsPath, h.ListModels)
	}, http.MethodGet, listModelsPath, "", actorID)
	return rec.Code, rec.Body.String()
}

func TestListModelsReturnsDefaultAndModels(t *testing.T) {
	ctxLen := 128000
	svc := &mockArticleService{
		available:    true,
		defaultModel: "openrouter/free",
		listModelsFn: func(ctx context.Context) ([]AIModel, error) {
			return []AIModel{
				{ID: "openai/gpt-4o", Name: "OpenAI: GPT-4o", ContextLength: &ctxLen, Pricing: AIModelPricing{Prompt: "0.0000025", Completion: "0.00001"}},
				{ID: "x/y:free", Name: "X", Pricing: AIModelPricing{Prompt: "0", Completion: "0"}, IsFree: true},
			}, nil
		},
	}
	status, raw := serveModelsRoute(t, svc, "user-1")
	want := `{"success":true,"message":"AI models retrieved successfully","data":{"default_model":"openrouter/free","models":[` +
		`{"id":"openai/gpt-4o","name":"OpenAI: GPT-4o","context_length":128000,"pricing":{"prompt":"0.0000025","completion":"0.00001"},"is_free":false},` +
		`{"id":"x/y:free","name":"X","context_length":null,"pricing":{"prompt":"0","completion":"0"},"is_free":true}]}}`
	if status != http.StatusOK || strings.TrimSpace(raw) != want {
		t.Fatalf("got %d\n%s\nwant\n%s", status, raw, want)
	}
}

func TestListModelsEmptyListIsArray(t *testing.T) {
	svc := &mockArticleService{available: true, listModelsFn: func(ctx context.Context) ([]AIModel, error) { return nil, nil }}
	status, raw := serveModelsRoute(t, svc, "user-1")
	if status != http.StatusOK || !strings.Contains(raw, `"models":[]`) {
		t.Fatalf("got %d %s, want models: []", status, raw)
	}
}

func TestListModelsErrors(t *testing.T) {
	status, raw := serveModelsRoute(t, &mockArticleService{available: false}, "user-1")
	if status != http.StatusServiceUnavailable || !strings.Contains(raw, `"message":"AI article generation is not available"`) {
		t.Fatalf("unavailable: got %d %s, want 503", status, raw)
	}

	failing := &mockArticleService{available: true, listModelsFn: func(ctx context.Context) ([]AIModel, error) {
		return nil, errors.Join(ErrAIModelsFetchFailed, errors.New("dial tcp: refused"))
	}}
	status, raw = serveModelsRoute(t, failing, "user-1")
	if status != http.StatusBadGateway || !strings.Contains(raw, `"message":"Failed to fetch AI models"`) || strings.Contains(raw, "refused") {
		t.Fatalf("fetch failure: got %d %s, want 502 without upstream detail", status, raw)
	}

	status, _ = serveModelsRoute(t, &mockArticleService{available: true}, "")
	if status != http.StatusUnauthorized {
		t.Fatalf("no user: got %d, want 401", status)
	}
}
