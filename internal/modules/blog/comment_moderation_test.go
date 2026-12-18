package blog

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"echobackend/pkg/validator"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v5"
)

const (
	modOwnerID   = "0190a000-0000-7000-8000-00000000000a"
	modAuthorID  = "0190a000-0000-7000-8000-00000000000b"
	modReaderID  = "0190a000-0000-7000-8000-00000000000c"
	modAdminID   = "0190a000-0000-7000-8000-00000000000d"
	modCommentID = "0190a000-0000-7000-8000-0000000000c1"
)

type onlyAdmin string

func (a onlyAdmin) IsSuperAdmin(_ context.Context, userID string) bool { return userID == string(a) }

// moderatedRepo serves one comment by modAuthorID on modOwnerID's post.
func moderatedRepo(status string) *mockCommentRepo {
	owner, title, slug := modOwnerID, "My post", "my-post"
	return &mockCommentRepo{
		getCommentByIDFn: func(ctx context.Context, id string) (*PostComment, error) {
			return &PostComment{
				ID: id, PostID: validPostID, CreatedBy: modAuthorID, Text: "buy followers", Status: status,
				Post: &Post{ID: validPostID, Title: &title, Slug: &slug, CreatedBy: &owner},
			}, nil
		},
	}
}

func commentablePosts() *mockPostRepo {
	return &mockPostRepo{getPostByIDFn: func(ctx context.Context, id string) (*Post, error) {
		return &Post{ID: id}, nil
	}}
}

// serveComments drives one request through the module's real comment routes,
// with actorID standing in for the auth middleware.
func serveComments(t *testing.T, repo *mockCommentRepo, method, path, body, actorID string) (int, map[string]any) {
	t.Helper()
	pass := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c *echo.Context) error {
			c.Set("user", jwt.MapClaims{"user_id": actorID})
			return next(c)
		}
	}
	m := &Module{comment: NewCommentHandler(NewCommentService(repo, commentablePosts(), nil), onlyAdmin(modAdminID))}
	e := echo.New()
	e.Validator = validator.NewValidator()
	m.registerPostRoutes(e.Group("/api"), Guards{Auth: pass, OptionalAuth: pass, Admin: pass})

	req := httptest.NewRequestWithContext(context.Background(), method, "/api/posts"+path, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("invalid json %q: %v", rec.Body.String(), err)
	}
	return rec.Code, out
}

const modCommentPath = "/" + validPostID + "/comments/" + modCommentID

func TestDeleteComment_ByPostOwner(t *testing.T) {
	deleted := false
	repo := moderatedRepo(CommentStatusVisible)
	repo.deleteCommentFn = func(ctx context.Context, id string) error { deleted = true; return nil }
	svc := NewCommentService(repo, nil, nil)

	if err := svc.DeleteComment(context.Background(), validPostID, modCommentID, modReaderID, false); !errors.Is(err, ErrCommentNotOwned) || deleted {
		t.Fatalf("stranger: err = %v, deleted = %v", err, deleted)
	}
	if err := svc.DeleteComment(context.Background(), validPostID, modCommentID, modOwnerID, false); err != nil || !deleted {
		t.Fatalf("post owner: err = %v, deleted = %v", err, deleted)
	}
}

func TestModeration_OnlyPostOwnerOrAdmin(t *testing.T) {
	routes := []struct{ method, path, body string }{
		{http.MethodPatch, modCommentPath + "/status", `{"status":"hidden"}`},
		{http.MethodGet, modCommentPath + "/reports", ""},
		{http.MethodPatch, modCommentPath + "/reports", `{"status":"dismissed"}`},
	}
	for _, r := range routes {
		for actor, want := range map[string]int{
			modOwnerID: http.StatusOK, modAdminID: http.StatusOK,
			modAuthorID: http.StatusForbidden, modReaderID: http.StatusForbidden,
		} {
			repo := moderatedRepo(CommentStatusVisible)
			if want == http.StatusOK { // refused callers must reach none of these
				repo.setStatusFn = func(ctx context.Context, id, status, moderatorID string) error {
					if id != modCommentID || status != CommentStatusHidden || moderatorID != actor {
						t.Errorf("SetCommentStatus(%s, %s, %s)", id, status, moderatorID)
					}
					return nil
				}
				repo.listReportsFn = func(ctx context.Context, commentID string) ([]*CommentReport, error) {
					reporter := modReaderID
					return []*CommentReport{{ID: "r1", CommentID: commentID, ReporterID: &reporter, Reason: "spam", Status: "pending"}}, nil
				}
				repo.resolveReportsFn = func(ctx context.Context, commentID, status, reviewerID string) (int64, error) {
					if status != CommentReportStatusDismissed || reviewerID != actor {
						t.Errorf("ResolveReports(%s, %s)", status, reviewerID)
					}
					return 2, nil
				}
			}
			code, out := serveComments(t, repo, r.method, r.path, r.body, actor)
			if code != want {
				t.Errorf("%s %s by %s: got %d %v, want %d", r.method, r.path, actor, code, out, want)
			}
			if raw, _ := json.Marshal(out); strings.Contains(string(raw), "reporter") {
				t.Errorf("reporter disclosed: %s", raw)
			}
		}
	}
}

func TestResolveCommentReports_NothingPending(t *testing.T) {
	repo := moderatedRepo(CommentStatusVisible)
	repo.resolveReportsFn = func(ctx context.Context, commentID, status, reviewerID string) (int64, error) { return 0, nil }
	code, out := serveComments(t, repo, http.MethodPatch, modCommentPath+"/reports", `{"status":"reviewed"}`, modOwnerID)
	if code != http.StatusConflict || out["error"] != "comment has no pending reports" {
		t.Fatalf("got %d %v", code, out)
	}
}

func TestReportComment(t *testing.T) {
	tests := []struct {
		name, status, actor, body string
		want                      int
	}{
		{"reader", CommentStatusVisible, modReaderID, `{"reason":"spam","details":"  "}`, http.StatusCreated},
		{"own comment", CommentStatusVisible, modAuthorID, `{"reason":"spam"}`, http.StatusBadRequest},
		{"hidden comment", CommentStatusHidden, modReaderID, `{"reason":"spam"}`, http.StatusNotFound},
		{"spam comment", CommentStatusSpam, modReaderID, `{"reason":"spam"}`, http.StatusNotFound},
		{"missing reason", CommentStatusVisible, modReaderID, `{}`, http.StatusUnprocessableEntity},
		{"unknown reason", CommentStatusVisible, modReaderID, `{"reason":"boring"}`, http.StatusUnprocessableEntity},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stored *CommentReport
			repo := moderatedRepo(tt.status)
			repo.createReportFn = func(ctx context.Context, report *CommentReport) error { stored = report; return nil }
			code, out := serveComments(t, repo, http.MethodPost, modCommentPath+"/reports", tt.body, tt.actor)
			if code != tt.want || (stored != nil) != (tt.want == http.StatusCreated) {
				t.Fatalf("got %d %v, stored %+v", code, out, stored)
			}
			if stored != nil && (stored.Details != nil || *stored.ReporterID != tt.actor || stored.Status != CommentReportStatusPending) {
				t.Fatalf("unexpected report %+v", stored)
			}
		})
	}
}

func TestCommentModeration_RejectsBadInput(t *testing.T) {
	tests := []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPatch, "/nope/comments/" + modCommentID + "/status", `{"status":"hidden"}`, http.StatusBadRequest},
		{http.MethodPatch, "/" + validPostID + "/comments/nope/status", `{"status":"hidden"}`, http.StatusBadRequest},
		{http.MethodPatch, modCommentPath + "/status", `{"status":"deleted"}`, http.StatusUnprocessableEntity},
		{http.MethodPatch, modCommentPath + "/reports", `{"status":"pending"}`, http.StatusUnprocessableEntity},
		{http.MethodGet, "/me/comments?status=deleted", "", http.StatusUnprocessableEntity},
		{http.MethodGet, "/me/comments?post_id=nope", "", http.StatusUnprocessableEntity},
		{http.MethodGet, "/me/comments/counts?search=" + strings.Repeat("a", 201), "", http.StatusUnprocessableEntity},
	}
	for _, tt := range tests {
		if code, out := serveComments(t, moderatedRepo(CommentStatusVisible), tt.method, tt.path, tt.body, modOwnerID); code != tt.want {
			t.Errorf("%s %s: got %d %v, want %d", tt.method, tt.path, code, out, tt.want)
		}
	}
}

func TestCommentsOnMyPosts(t *testing.T) {
	repo := moderatedRepo(CommentStatusHidden)
	repo.summaries = map[string]CommentReportSummary{"c1": {Pending: 3, Reasons: []string{"spam", "other"}}}
	repo.listByOwnerFn = func(ctx context.Context, ownerID string, filter OwnerCommentFilter, limit, offset int) ([]*PostComment, int64, error) {
		if ownerID != modOwnerID || filter != (OwnerCommentFilter{PostID: validPostID, Search: "buy now"}) || limit != 20 || offset != 40 {
			t.Errorf("ListByPostOwner(%s, %+v, %d, %d)", ownerID, filter, limit, offset)
		}
		slug := "my-post"
		return []*PostComment{
			{ID: "c1", Status: CommentStatusHidden, Post: &Post{ID: validPostID, Slug: &slug}},
			{ID: "c2", Status: CommentStatusVisible},
		}, 42, nil
	}
	code, out := serveComments(t, repo, http.MethodGet, "/me/comments?status=all&offset=40&search=+buy+now+&post_id="+validPostID, "", modOwnerID)
	if code != http.StatusOK {
		t.Fatalf("got %d %v", code, out)
	}
	raw, _ := json.Marshal(out["data"])
	for _, want := range []string{
		`"id":"c1"`, `"status":"hidden"`, `"slug":"my-post"`,
		`"reports":{"pending":3,"reasons":["spam","other"]}`, `"reports":{"pending":0,"reasons":[]}`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("missing %s in %s", want, raw)
		}
	}
	if meta, _ := out["meta"].(map[string]any); meta["total_items"] != float64(42) {
		t.Errorf("meta = %v", out["meta"])
	}

	repo.countByOwnerFn = func(ctx context.Context, ownerID string, filter OwnerCommentFilter) (*CommentStatusCounts, error) {
		return &CommentStatusCounts{All: 7, Visible: 5, Spam: 2, Reported: 1}, nil
	}
	code, out = serveComments(t, repo, http.MethodGet, "/me/comments/counts", "", modOwnerID)
	raw, _ = json.Marshal(out["data"])
	if code != http.StatusOK || string(raw) != `{"all":7,"hidden":0,"reported":1,"spam":2,"visible":5}` {
		t.Fatalf("counts: got %d %s", code, raw)
	}
}
