package aichat

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"echobackend/config"
	"echobackend/internal/platform/openrouter"
)

// ArticleGenerationService drafts a blog article with an OpenRouter model
// (the configured default unless the request names another). Nothing is read
// from or written to the DB; the only state is the in-memory model list cache.
type ArticleGenerationService interface {
	// Available reports whether an article can be generated: an OpenRouter
	// client is wired, OPENROUTER_API_KEY is non-blank and
	// OPENROUTER_DEFAULT_MODEL is set.
	Available() bool
	// DefaultModel is the trimmed OPENROUTER_DEFAULT_MODEL.
	DefaultModel() string
	// ListModels returns the text-output OpenRouter models sorted by name,
	// cached for an hour (a stale list is served when a refresh fails). It
	// returns ErrAIArticleGenerationUnavailable when not Available and
	// ErrAIModelsFetchFailed when no list can be had. The slice is shared:
	// callers must not modify it.
	ListModels(ctx context.Context) ([]AIModel, error)
	// GenerateArticleStream streams the article. The chunk channel delivers
	// text deltas; afterwards exactly one of complete or errCh carries a value,
	// then all three channels close. When the service is not Available it
	// returns ErrAIArticleGenerationUnavailable and nil channels without
	// calling OpenRouter. req.Model (trimmed) picks the model, blank meaning
	// the default; it is not checked against ListModels here.
	GenerateArticleStream(ctx context.Context, req *GenerateArticleRequest) (<-chan string, <-chan GeneratedArticle, <-chan error, error)
}

// articleTemperature is fixed: the endpoint exposes no temperature control.
const articleTemperature = 0.7

const (
	defaultArticleTone   = "informative"
	defaultArticleLength = "medium"
)

const articleSystemPrompt = `You are an expert blog writer for pilput, a publishing platform for writers. Write a complete, original, well-structured blog article based on the user's request.

Output rules:
- Respond with HTML only. Do not use Markdown and do not wrap the answer in code fences.
- Do not include <html>, <head>, <body>, <style> or <script> tags, images, or inline styles.
- Start with the article title in a single <h1> element.
- Write the body using only these tags: <h2>, <h3>, <p>, <ul>, <ol>, <li>, <strong>, <em>, <blockquote>, <code>, <pre>, <a href="...">. The only attributes allowed are href on <a> and class="language-..." on <code> inside <pre>, naming the code's language.
- Write in the same language as the user's request.
- Do not add any commentary before or after the article.

Diagram rules:
- Diagrams are optional and most articles need none. Add one only when the user asks for it or when it explains a process, interaction, structure or comparison much better than text. Use at most 2 unless the user asks for more, and none if the user asks for no diagrams.
- Write each diagram as Mermaid source in exactly this form, with real line breaks between statements:
<pre><code class="language-mermaid">flowchart LR
  A["Draft"] --&gt; B{"Ready?"}
  B --&gt;|Yes| C["Publish"]</code></pre>
- Inside the diagram, escape & as &amp;, < as &lt; and > as &gt;. Do not add any HTML tags.
- Use only flowchart, sequenceDiagram, erDiagram, mindmap, pie or xychart-beta, with simple, valid syntax. Keep diagrams small (about 12 nodes at most) with short labels, and put flowchart labels in double quotes.
- Do not use init directives, frontmatter, custom styles, icons, images, links or click actions in diagrams.
- Use pie or xychart-beta only with numbers provided by the user. Never invent data.
- Introduce each diagram in the text before it, so the article still makes sense without it.`

var articleToneDescriptions = map[string]string{
	"informative":  "informative and clear",
	"professional": "professional and authoritative",
	"casual":       "casual and friendly",
	"storytelling": "narrative, storytelling style",
}

var articleLengthWords = map[string]int{
	"short":  400,
	"medium": 800,
	"long":   1500,
}

// articleLengthMaxTokens caps the completion sent to OpenRouter: well above
// the HTML for the target length, leaving room for reasoning models, but far
// below a model's full output limit.
var articleLengthMaxTokens = map[string]int{
	"short":  8_000,
	"medium": 12_000,
	"long":   16_000,
}

type articleGenerationService struct {
	openRouter openrouter.Client
	config     *config.Config
	models     *modelCatalog
}

func NewArticleGenerationService(openRouter openrouter.Client, cfg *config.Config) ArticleGenerationService {
	s := &articleGenerationService{openRouter: openRouter, config: cfg}
	s.models = newModelCatalog(func(ctx context.Context) ([]openrouter.Model, error) {
		return s.openRouter.ListModels(ctx)
	})
	return s
}

func (s *articleGenerationService) Available() bool {
	if s.openRouter == nil || s.config == nil {
		return false
	}
	return strings.TrimSpace(s.config.OpenRouter.APIKey) != "" && s.defaultModel() != ""
}

func (s *articleGenerationService) DefaultModel() string {
	return s.defaultModel()
}

func (s *articleGenerationService) ListModels(ctx context.Context) ([]AIModel, error) {
	if !s.Available() {
		return nil, ErrAIArticleGenerationUnavailable
	}
	models, err := s.models.Models(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrAIModelsFetchFailed, err)
	}
	return models, nil
}

func (s *articleGenerationService) defaultModel() string {
	if s.config == nil {
		return ""
	}
	return strings.TrimSpace(s.config.OpenRouter.DefaultModel)
}

func (s *articleGenerationService) GenerateArticleStream(ctx context.Context, req *GenerateArticleRequest) (<-chan string, <-chan GeneratedArticle, <-chan error, error) {
	if !s.Available() {
		return nil, nil, nil, ErrAIArticleGenerationUnavailable
	}

	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = s.defaultModel()
	}
	upstreamChunks, usageCh, upstreamErrCh := s.openRouter.GenerateStream(ctx, buildArticleMessages(req), &model, articleTemperature, articleMaxTokens(req))
	outChunks := make(chan string)
	complete := make(chan GeneratedArticle, 1)
	errCh := make(chan error, 1)

	go func() {
		defer close(outChunks)
		defer close(complete)
		defer close(errCh)

		// Reasoning deltas are dropped: article drafts only stream content.
		var content strings.Builder
		for delta := range upstreamChunks {
			if delta.Content == "" {
				continue
			}
			content.WriteString(delta.Content)
			select {
			case <-ctx.Done():
				errCh <- ctx.Err()
				return
			case outChunks <- delta.Content:
			}
		}

		if err, ok := <-upstreamErrCh; ok && err != nil {
			errCh <- err
			return
		}
		// Drain usage so the client goroutine is never left blocked; it is
		// not reported for article drafts.
		if usageCh != nil {
			<-usageCh
		}
		if content.Len() == 0 {
			errCh <- ErrAIEmptyResponse
			return
		}
		complete <- GeneratedArticle{Content: content.String(), Model: model}
	}()

	return outChunks, complete, errCh, nil
}

// articleMaxTokens is the completion cap for the requested length; unknown or
// blank falls back to the default length.
func articleMaxTokens(req *GenerateArticleRequest) int {
	if n, ok := articleLengthMaxTokens[strings.TrimSpace(req.Length)]; ok {
		return n
	}
	return articleLengthMaxTokens[defaultArticleLength]
}

// buildArticleMessages returns the system + user messages sent to OpenRouter.
func buildArticleMessages(req *GenerateArticleRequest) []openrouter.Message {
	return []openrouter.Message{
		{Role: "system", Content: articleSystemPrompt},
		{Role: "user", Content: buildArticleUserPrompt(req)},
	}
}

// buildArticleUserPrompt renders the user message; unknown or blank tone and
// length fall back to the defaults, and a blank title is left out.
func buildArticleUserPrompt(req *GenerateArticleRequest) string {
	tone, ok := articleToneDescriptions[strings.TrimSpace(req.Tone)]
	if !ok {
		tone = articleToneDescriptions[defaultArticleTone]
	}
	words, ok := articleLengthWords[strings.TrimSpace(req.Length)]
	if !ok {
		words = articleLengthWords[defaultArticleLength]
	}

	lines := []string{
		"Write a blog article about: " + strings.TrimSpace(req.Prompt),
		"Tone: " + tone,
		"Length: about " + strconv.Itoa(words) + " words",
	}
	if title := strings.TrimSpace(req.Title); title != "" {
		lines = append(lines, "Working title: "+title)
	}
	return strings.Join(lines, "\n")
}
