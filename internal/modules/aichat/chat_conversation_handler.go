package aichat

import (
	"echobackend/internal/middleware"
	"echobackend/internal/platform/openrouter"
	"echobackend/pkg/response"
	"echobackend/pkg/validator"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/labstack/echo/v5"
)

type ChatConversationHandler struct {
	chatConversationService ChatConversationService
}

func NewChatConversationHandler(chatConversationService ChatConversationService) *ChatConversationHandler {
	return &ChatConversationHandler{
		chatConversationService: chatConversationService,
	}
}

func (h *ChatConversationHandler) CreateConversation(c *echo.Context) error {
	var conversationReq CreateChatConversationRequest
	if err := c.Bind(&conversationReq); err != nil {
		return response.BadRequest(c, "Failed to create conversation", err)
	}

	if err := c.Validate(conversationReq); err != nil {
		return response.FromValidateError(c, err)
	}

	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		return response.Unauthorized(c, "User not authenticated")
	}

	newConversation, err := h.chatConversationService.CreateConversation(c.Request().Context(), userID, &conversationReq)
	if err != nil {
		return response.InternalServerError(c, "Failed to create conversation", err)
	}

	return response.Created(c, "Successfully created conversation", newConversation)
}

func (h *ChatConversationHandler) CreateConversationStream(c *echo.Context) error {
	var req CreateChatConversationStreamRequest
	if err := c.Bind(&req); err != nil {
		return response.BadRequest(c, "Failed to create conversation stream", err)
	}
	if err := c.Validate(req); err != nil {
		return response.FromValidateError(c, err)
	}

	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		return response.Unauthorized(c, "User not authenticated")
	}

	result, chunks, complete, errCh, err := h.chatConversationService.CreateConversationStream(c.Request().Context(), userID, &req)
	if err != nil {
		return h.respondChatError(c, "Failed to create conversation stream", err)
	}
	if chunks == nil {
		return response.Created(c, "Message created successfully", []any{result.UserMessage})
	}
	return streamChatEvents(c, map[string]any{
		"type": "conversation_created",
		"data": map[string]any{
			"conversation_id": result.ConversationID,
			"user_message":    result.UserMessage,
		},
	}, chunks, complete, errCh)
}

func (h *ChatConversationHandler) GetConversation(c *echo.Context) error {
	id := c.Param("id")
	if !validator.IsValidUUID(id) {
		return response.BadRequest(c, MsgInvalidConversationID, nil)
	}

	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		return response.Unauthorized(c, "User not authenticated")
	}

	conversation, err := h.chatConversationService.GetConversationByID(c.Request().Context(), id, userID)
	if err != nil {
		return h.respondChatError(c, "Failed to get conversation", err)
	}

	return response.Success(c, "Successfully retrieved conversation", conversation)
}

func (h *ChatConversationHandler) GetConversations(c *echo.Context) error {
	limit, offset := response.ParsePaginationParams(c, 10)

	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		return response.Unauthorized(c, "User not authenticated")
	}

	conversations, total, err := h.chatConversationService.GetUserConversations(c.Request().Context(), userID, offset, limit)
	if err != nil {
		return h.respondChatError(c, "Failed to get conversations", err)
	}

	meta := response.CalculatePaginationMeta(total, offset, limit)
	return response.SuccessWithMeta(c, "Successfully retrieved conversations", conversations, meta)
}

func (h *ChatConversationHandler) UpdateConversation(c *echo.Context) error {
	id := c.Param("id")
	if !validator.IsValidUUID(id) {
		return response.BadRequest(c, MsgInvalidConversationID, nil)
	}
	var updateDTO UpdateChatConversationRequest
	if err := c.Bind(&updateDTO); err != nil {
		return response.BadRequest(c, "Failed to update conversation", err)
	}

	if err := c.Validate(updateDTO); err != nil {
		return response.FromValidateError(c, err)
	}

	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		return response.Unauthorized(c, "User not authenticated")
	}

	updatedConversation, err := h.chatConversationService.UpdateConversation(c.Request().Context(), id, userID, &updateDTO)
	if err != nil {
		return h.respondChatError(c, "Failed to update conversation", err)
	}

	return response.Success(c, "Conversation updated successfully", updatedConversation)
}

func (h *ChatConversationHandler) DeleteConversation(c *echo.Context) error {
	id := c.Param("id")
	if !validator.IsValidUUID(id) {
		return response.BadRequest(c, MsgInvalidConversationID, nil)
	}

	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		return response.Unauthorized(c, "User not authenticated")
	}

	err := h.chatConversationService.DeleteConversation(c.Request().Context(), id, userID)
	if err != nil {
		return h.respondChatError(c, "Failed to delete conversation", err)
	}

	return response.Success(c, "Successfully deleted conversation", nil)
}

func (h *ChatConversationHandler) CreateMessage(c *echo.Context) error {
	conversationID := c.Param("conversationId")
	if !validator.IsValidUUID(conversationID) {
		return response.BadRequest(c, MsgInvalidConversationID, nil)
	}

	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		return response.Unauthorized(c, "User not authenticated")
	}

	var req CreateChatMessageRequest
	if err := c.Bind(&req); err != nil {
		return response.BadRequest(c, "Failed to create message", err)
	}
	if err := c.Validate(req); err != nil {
		return response.FromValidateError(c, err)
	}

	messages, err := h.chatConversationService.CreateMessage(c.Request().Context(), userID, conversationID, &req)
	if err != nil {
		return h.respondChatError(c, "Failed to create message", err)
	}
	return response.Created(c, "Messages created successfully", messages)
}

func (h *ChatConversationHandler) CreateMessageStream(c *echo.Context) error {
	conversationID := c.Param("conversationId")
	if !validator.IsValidUUID(conversationID) {
		return response.BadRequest(c, MsgInvalidConversationID, nil)
	}

	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		return response.Unauthorized(c, "User not authenticated")
	}

	var req CreateChatMessageRequest
	if err := c.Bind(&req); err != nil {
		return response.BadRequest(c, "Failed to create message stream", err)
	}
	if err := c.Validate(req); err != nil {
		return response.FromValidateError(c, err)
	}

	result, chunks, complete, errCh, err := h.chatConversationService.CreateStreamingMessage(c.Request().Context(), userID, conversationID, &req)
	if err != nil {
		return h.respondChatError(c, "Failed to create message stream", err)
	}
	if chunks == nil {
		return response.Created(c, "Message created successfully", []any{result.UserMessage})
	}
	return streamChatEvents(c, map[string]any{
		"type": "user_message",
		"data": result.UserMessage,
	}, chunks, complete, errCh)
}

func (h *ChatConversationHandler) GetMessages(c *echo.Context) error {
	conversationID := c.Param("conversationId")
	if !validator.IsValidUUID(conversationID) {
		return response.BadRequest(c, MsgInvalidConversationID, nil)
	}

	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		return response.Unauthorized(c, "User not authenticated")
	}

	messages, err := h.chatConversationService.GetMessages(c.Request().Context(), conversationID, userID)
	if err != nil {
		return h.respondChatError(c, "Failed to get messages", err)
	}
	return response.Success(c, "Messages fetched successfully", messages)
}

func (h *ChatConversationHandler) GetMessage(c *echo.Context) error {
	id := c.Param("messageId")
	if !validator.IsValidUUID(id) {
		return response.BadRequest(c, MsgInvalidMessageID, nil)
	}

	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		return response.Unauthorized(c, "User not authenticated")
	}

	message, err := h.chatConversationService.GetMessage(c.Request().Context(), id, userID)
	if err != nil {
		return h.respondChatError(c, "Failed to get message", err)
	}
	return response.Success(c, "Message fetched successfully", message)
}

func (h *ChatConversationHandler) DeleteMessage(c *echo.Context) error {
	id := c.Param("messageId")
	if !validator.IsValidUUID(id) {
		return response.BadRequest(c, MsgInvalidMessageID, nil)
	}

	userID, ok := middleware.UserIDFromContext(c)
	if !ok {
		return response.Unauthorized(c, "User not authenticated")
	}

	message, err := h.chatConversationService.DeleteMessage(c.Request().Context(), id, userID)
	if err != nil {
		return h.respondChatError(c, "Failed to delete message", err)
	}
	return response.Success(c, "Message deleted successfully", message)
}

func (h *ChatConversationHandler) respondChatError(c *echo.Context, message string, err error) error {
	switch {
	case errors.Is(err, ErrChatConversationNotFound), errors.Is(err, ErrChatMessageNotFound):
		return response.NotFound(c, message, err)
	case errors.Is(err, ErrConversationNotOwned):
		return response.Forbidden(c, err.Error())
	default:
		return response.InternalServerError(c, message, err)
	}
}

// chatStreamWriteTimeout bounds each SSE frame write of an AI chat stream.
// The server's 60s WriteTimeout is absolute for the whole response, so it
// would cut a long generation (the OpenRouter client allows 90s); every frame
// instead pushes the write deadline this far ahead.
const chatStreamWriteTimeout = 10 * time.Second

// streamChatEvents writes the AI chat SSE stream: the initial event, every
// `ai_reasoning` / `ai_chunk`, then exactly one of `ai_complete` or `error`, and always a final
// `data: [DONE]`. A failed write means the client is gone; the handler then
// returns, which cancels the request context and stops the producer.
func streamChatEvents(c *echo.Context, initialEvent map[string]any, chunks <-chan openrouter.Delta, complete <-chan ChatMessageResponse, errCh <-chan error) error {
	write := openAIStream(c)

	if initialEvent != nil {
		if err := writeSSE(write, initialEvent); err != nil {
			return nil //nolint:nilerr // write failed: the client is gone, nothing left to report
		}
	}

	for delta := range chunks {
		event := map[string]any{"type": "ai_chunk", "data": delta.Content}
		if delta.Reasoning != "" {
			event = map[string]any{"type": "ai_reasoning", "data": delta.Reasoning}
		}
		if err := writeSSE(write, event); err != nil {
			return nil //nolint:nilerr // write failed: the client is gone, nothing left to report
		}
	}

	if err, ok := <-errCh; ok && err != nil {
		chatLog.Error("chat stream failed", "error", err)
		if err := writeSSE(write, map[string]any{
			"type": "error",
			"data": streamErrorMessage(err),
		}); err != nil {
			return nil //nolint:nilerr // write failed: the client is gone, nothing left to report
		}
	} else if msg, ok := <-complete; ok {
		if err := writeSSE(write, map[string]any{
			"type": "ai_complete",
			"data": msg,
		}); err != nil {
			return nil //nolint:nilerr // write failed: the client is gone, nothing left to report
		}
	}

	_ = write([]byte("data: [DONE]\n\n"))
	return nil
}

// openAIStream starts a 200 text/event-stream response for an AI stream and
// returns a frame writer that pushes the write deadline before every frame
// and flushes after it.
func openAIStream(c *echo.Context) func([]byte) error {
	res := c.Response()
	rc := http.NewResponseController(res)
	// The request body is already bound. Lift the server's ReadTimeout so it
	// cannot fire mid-stream and cancel the request context, which would abort
	// the upstream call (and, for chat, skip saving the assistant reply).
	_ = rc.SetReadDeadline(time.Time{})

	res.Header().Set(echo.HeaderContentType, "text/event-stream")
	res.Header().Set(echo.HeaderCacheControl, "no-cache")
	res.Header().Set("Connection", "keep-alive")
	res.WriteHeader(http.StatusOK)

	return func(frame []byte) error {
		if err := rc.SetWriteDeadline(time.Now().Add(chatStreamWriteTimeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
		if _, err := res.Write(frame); err != nil {
			return err
		}
		return rc.Flush()
	}
}

func writeSSE(write func([]byte) error, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return write([]byte("data: " + string(data) + "\n\n"))
}

// msgAIGenerationFailed is what clients see when the AI provider fails. The
// upstream detail (credit limits, key settings URLs, provider names) is only
// logged.
const msgAIGenerationFailed = "AI generation failed. Please try again later."

// streamErrorMessage is the `error` event text for err. Only our own errors
// are named; anything else gets the generic message. Callers log err.
func streamErrorMessage(err error) string {
	switch {
	case errors.Is(err, ErrChatAIResponseSaveFailed):
		return "Failed to save AI response"
	case errors.Is(err, ErrAIEmptyResponse):
		return ErrAIEmptyResponse.Error()
	default:
		return msgAIGenerationFailed
	}
}
