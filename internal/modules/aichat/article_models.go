package aichat

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"echobackend/internal/platform/openrouter"
)

// aiModelsCacheTTL is how long a fetched model list is served before the next
// request refreshes it.
const aiModelsCacheTTL = time.Hour

// freeRouterModelID is OpenRouter's router over free models.
const freeRouterModelID = "openrouter/free"

// AIModelPricing holds OpenRouter's USD-per-token prices as sent ("0" when absent).
type AIModelPricing struct {
	Prompt     string `json:"prompt"`
	Completion string `json:"completion"`
}

// AIModel is one selectable model of GET /api/ai/models.
type AIModel struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	ContextLength *int           `json:"context_length"`
	Pricing       AIModelPricing `json:"pricing"`
	IsFree        bool           `json:"is_free"`
}

// AIModelList is the `data` of GET /api/ai/models.
type AIModelList struct {
	DefaultModel string    `json:"default_model"`
	Models       []AIModel `json:"models"`
}

// mapAIModels keeps the models that have an id and can output text (a model
// without architecture/output_modalities is kept), maps them to AIModel and
// sorts them by name, case-insensitively (ties by id). It never returns nil.
func mapAIModels(raw []openrouter.Model) []AIModel {
	out := make([]AIModel, 0, len(raw))
	for _, m := range raw {
		if strings.TrimSpace(m.ID) == "" {
			continue
		}
		if m.Architecture != nil && m.Architecture.OutputModalities != nil && !slices.Contains(m.Architecture.OutputModalities, "text") {
			continue
		}
		name := m.Name
		if strings.TrimSpace(name) == "" {
			name = m.ID
		}
		pricing := AIModelPricing{Prompt: "0", Completion: "0"}
		if m.Pricing != nil {
			if m.Pricing.Prompt != "" {
				pricing.Prompt = string(m.Pricing.Prompt)
			}
			if m.Pricing.Completion != "" {
				pricing.Completion = string(m.Pricing.Completion)
			}
		}
		out = append(out, AIModel{
			ID:            m.ID,
			Name:          name,
			ContextLength: m.ContextLength,
			Pricing:       pricing,
			IsFree:        isFreeModel(m.ID, pricing),
		})
	}
	slices.SortStableFunc(out, func(a, b AIModel) int {
		return cmp.Or(
			strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
			strings.Compare(a.ID, b.ID),
		)
	})
	return out
}

// isFreeModel: openrouter/free, any `:free` variant, or both prices zero.
func isFreeModel(id string, pricing AIModelPricing) bool {
	if id == freeRouterModelID || strings.HasSuffix(id, ":free") {
		return true
	}
	return isZeroPrice(pricing.Prompt) && isZeroPrice(pricing.Completion)
}

func isZeroPrice(s string) bool {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return err == nil && f == 0
}

// modelCatalog caches the mapped model list in process for ttl. A failed
// refresh serves the previous (stale) list when there is one.
type modelCatalog struct {
	fetch func(ctx context.Context) ([]openrouter.Model, error)
	ttl   time.Duration
	now   func() time.Time

	// mu also serializes refreshes, so concurrent misses fetch once.
	mu        sync.Mutex
	models    []AIModel
	fetchedAt time.Time
}

func newModelCatalog(fetch func(ctx context.Context) ([]openrouter.Model, error)) *modelCatalog {
	return &modelCatalog{fetch: fetch, ttl: aiModelsCacheTTL, now: time.Now}
}

// Models returns the cached list, refreshing it when older than ttl. Callers
// must not modify the returned slice.
func (m *modelCatalog) Models(ctx context.Context) ([]AIModel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.models != nil && m.now().Sub(m.fetchedAt) < m.ttl {
		return m.models, nil
	}
	raw, err := m.fetch(ctx)
	if err != nil {
		if m.models != nil {
			aiLog.Warn("refreshing AI models failed, serving stale list", "error", err)
			return m.models, nil
		}
		return nil, err
	}
	m.models = mapAIModels(raw)
	m.fetchedAt = m.now()
	return m.models, nil
}
