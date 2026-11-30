package aichat

import (
	"echobackend/internal/middleware"
	"echobackend/pkg/applog"
	"echobackend/pkg/response"
	"errors"
	"slices"
	"strings"

	"github.com/labstack/echo/v5"
)

var aiLog = applog.Component("ai")

// MsgAIArticleUnavailable is the 503 message when AI is not configured.
const MsgAIArticleUnavailable = "AI article generation is not available"

// Messages of the model list and model selection.
const (
	MsgAIModelsRetrieved   = "AI models retrieved successfully"
	MsgAIModelsFetchFailed = "Failed to fetch AI models"
	MsgAIInvalidModel      = "Invalid model"
)

type AIHandler struct {
	articleService ArticleGenerationService
}

func NewAIHandler(articleService ArticleGenerationService) *AIHandler {
	return &AIHandler{articleService: articleService}
}

// GenerateArticle streams an AI-drafted blog article as SSE: `ai_chunk`
// events, then exactly one of `ai_complete` ({content, model}) or `error`,
// then `data: [DONE]`. Nothing is persisted.
func (h *AIHandler) GenerateArticle(c *echo.Context) error {
	if _, ok := middleware.UserIDFromContext(c); !ok {
		return response.Unauthorized(c, "User not authenticated")
	}

	var req GenerateArticleRequest
	if err := c.Bind(&req); err != nil {
		return response.BadRequest(c, "Failed to generate article", err)
	}
	req.Prompt = strings.TrimSpace(req.Prompt)
	req.Title = strings.TrimSpace(req.Title)
	req.Model = strings.TrimSpace(req.Model)
	if err := c.Validate(req); err != nil {
		return response.FromValidateError(c, err)
	}

	if !h.articleService.Available() {
		return response.ServiceUnavailable(c, MsgAIArticleUnavailable)
	}

	if req.Model != "" && req.Model != h.articleService.DefaultModel() {
		models, err := h.articleService.ListModels(c.Request().Context())
		if err != nil {
			return h.modelListError(c, err)
		}
		if !slices.ContainsFunc(models, func(m AIModel) bool { return m.ID == req.Model }) {
			return response.BadRequest(c, MsgAIInvalidModel, ErrAIModelNotAvailable)
		}
	}

	chunks, complete, errCh, err := h.articleService.GenerateArticleStream(c.Request().Context(), &req)
	if err != nil {
		if errors.Is(err, ErrAIArticleGenerationUnavailable) {
			return response.ServiceUnavailable(c, MsgAIArticleUnavailable)
		}
		return response.InternalServerError(c, "Failed to generate article", err)
	}
	return streamArticleEvents(c, chunks, complete, errCh)
}

// ListModels returns the text-output OpenRouter models a super admin can pick
// for article generation, plus the configured default model.
func (h *AIHandler) ListModels(c *echo.Context) error {
	if _, ok := middleware.UserIDFromContext(c); !ok {
		return response.Unauthorized(c, "User not authenticated")
	}
	if !h.articleService.Available() {
		return response.ServiceUnavailable(c, MsgAIArticleUnavailable)
	}

	models, err := h.articleService.ListModels(c.Request().Context())
	if err != nil {
		return h.modelListError(c, err)
	}
	if models == nil {
		models = []AIModel{}
	}
	return response.Success(c, MsgAIModelsRetrieved, AIModelList{
		DefaultModel: h.articleService.DefaultModel(),
		Models:       models,
	})
}

// modelListError maps a ListModels error: unavailable -> 503, else 502.
func (h *AIHandler) modelListError(c *echo.Context, err error) error {
	if errors.Is(err, ErrAIArticleGenerationUnavailable) {
		return response.ServiceUnavailable(c, MsgAIArticleUnavailable)
	}
	return response.BadGateway(c, MsgAIModelsFetchFailed, err)
}

// streamArticleEvents mirrors streamChatEvents without an initial event. A
// failed write means the client is gone; returning cancels the request
// context, which stops the producer.
func streamArticleEvents(c *echo.Context, chunks <-chan string, complete <-chan GeneratedArticle, errCh <-chan error) error {
	write := openAIStream(c)

	for chunk := range chunks {
		if writeSSE(write, map[string]any{"type": "ai_chunk", "data": chunk}) != nil {
			return nil //nolint:nilerr // write failed: the client is gone, nothing left to report
		}
	}

	var final map[string]any
	if streamErr, ok := <-errCh; ok && streamErr != nil {
		aiLog.Error("article stream failed", "error", streamErr)
		final = map[string]any{"type": "error", "data": streamErrorMessage(streamErr)}
	} else if article, ok := <-complete; ok {
		final = map[string]any{"type": "ai_complete", "data": article}
	}
	if final != nil && writeSSE(write, final) != nil {
		return nil //nolint:nilerr // write failed: the client is gone, nothing left to report
	}

	_ = write([]byte("data: [DONE]\n\n"))
	return nil
}
