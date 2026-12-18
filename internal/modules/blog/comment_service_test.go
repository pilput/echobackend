package blog

import (
	"context"
	"errors"
	"testing"
)

// ---- Inlined Comment Service Mocks --------------------------------------------

type mockCommentRepo struct {
	createCommentFn       func(ctx context.Context, comment *PostComment) error
	getCommentsByPostIDFn func(ctx context.Context, postID string) ([]*PostComment, error)
	getCommentByIDFn      func(ctx context.Context, id string) (*PostComment, error)
	updateCommentFn       func(ctx context.Context, comment *PostComment) error
	deleteCommentFn       func(ctx context.Context, id string) error
	setStatusFn           func(ctx context.Context, id, status, moderatorID string) error
	listByOwnerFn         func(ctx context.Context, ownerID string, filter OwnerCommentFilter, limit, offset int) ([]*PostComment, int64, error)
	countByOwnerFn        func(ctx context.Context, ownerID string, filter OwnerCommentFilter) (*CommentStatusCounts, error)
	createReportFn        func(ctx context.Context, report *CommentReport) error
	listReportsFn         func(ctx context.Context, commentID string) ([]*CommentReport, error)
	resolveReportsFn      func(ctx context.Context, commentID, status, reviewerID string) (int64, error)
	summaries             map[string]CommentReportSummary
}

func (m *mockCommentRepo) CreateComment(ctx context.Context, comment *PostComment) error {
	if m.createCommentFn != nil {
		return m.createCommentFn(ctx, comment)
	}
	return nil
}
func (m *mockCommentRepo) GetCommentsByPostID(ctx context.Context, postID string) ([]*PostComment, error) {
	if m.getCommentsByPostIDFn != nil {
		return m.getCommentsByPostIDFn(ctx, postID)
	}
	return nil, nil
}
func (m *mockCommentRepo) GetCommentByID(ctx context.Context, id string) (*PostComment, error) {
	if m.getCommentByIDFn != nil {
		return m.getCommentByIDFn(ctx, id)
	}
	return nil, nil
}

// GetCommentByPostAndID reuses getCommentByIDFn and emulates the post scope:
// a stubbed comment whose PostID differs from postID is not found.
func (m *mockCommentRepo) GetCommentByPostAndID(ctx context.Context, postID string, id string) (*PostComment, error) {
	comment, err := m.GetCommentByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if comment == nil || (comment.PostID != "" && comment.PostID != postID) {
		return nil, ErrCommentNotFound
	}
	return comment, nil
}
func (m *mockCommentRepo) UpdateComment(ctx context.Context, comment *PostComment) error {
	if m.updateCommentFn != nil {
		return m.updateCommentFn(ctx, comment)
	}
	return nil
}
func (m *mockCommentRepo) DeleteComment(ctx context.Context, id, _ string) error {
	if m.deleteCommentFn != nil {
		return m.deleteCommentFn(ctx, id)
	}
	return nil
}

// The moderation methods have no default: an unstubbed call panics, so tests
// prove that refused requests never reach them.

func (m *mockCommentRepo) SetCommentStatus(ctx context.Context, id, status, moderatorID string) error {
	return m.setStatusFn(ctx, id, status, moderatorID)
}
func (m *mockCommentRepo) ListByPostOwner(ctx context.Context, ownerID string, filter OwnerCommentFilter, limit, offset int) ([]*PostComment, int64, error) {
	return m.listByOwnerFn(ctx, ownerID, filter, limit, offset)
}
func (m *mockCommentRepo) CountByPostOwner(ctx context.Context, ownerID string, filter OwnerCommentFilter) (*CommentStatusCounts, error) {
	return m.countByOwnerFn(ctx, ownerID, filter)
}
func (m *mockCommentRepo) CreateReport(ctx context.Context, report *CommentReport) error {
	return m.createReportFn(ctx, report)
}
func (m *mockCommentRepo) ListReports(ctx context.Context, commentID string) ([]*CommentReport, error) {
	return m.listReportsFn(ctx, commentID)
}
func (m *mockCommentRepo) ResolveReports(ctx context.Context, commentID, status, reviewerID string) (int64, error) {
	return m.resolveReportsFn(ctx, commentID, status, reviewerID)
}
func (m *mockCommentRepo) PendingReportSummaries(ctx context.Context, commentIDs []string) (map[string]CommentReportSummary, error) {
	return m.summaries, nil
}

type mockNotificationService struct {
	createNotificationFn func(ctx context.Context, req *Notification) error
}

func (m *mockNotificationService) Notify(ctx context.Context, req *Notification) error {
	if m.createNotificationFn != nil {
		return m.createNotificationFn(ctx, req)
	}
	return nil
}

// ---- Test Cases ---------------------------------------------------------------

func TestCreateComment(t *testing.T) {
	ctx := context.Background()
	postID := "post-uuid"
	postAuthor := "author-uuid"
	commenterID := "commenter-uuid"

	t.Run("post not found", func(t *testing.T) {
		mockPost := &mockPostRepo{
			getPostByIDFn: func(ctx context.Context, id string) (*Post, error) {
				return nil, ErrPostNotFound
			},
		}
		svc := NewCommentService(&mockCommentRepo{}, mockPost, nil)
		_, err := svc.CreateComment(ctx, postID, &CreateCommentRequest{Text: "Test comment"}, commenterID)
		if !errors.Is(err, ErrPostNotFound) {
			t.Fatalf("expected ErrPostNotFound, got %v", err)
		}
	})

	t.Run("success with notification", func(t *testing.T) {
		mockPost := &mockPostRepo{
			getPostByIDFn: func(ctx context.Context, id string) (*Post, error) {
				return &Post{ID: id, CreatedBy: &postAuthor}, nil
			},
		}

		commentText := "Nice post!"
		mockComment := &mockCommentRepo{
			createCommentFn: func(ctx context.Context, comment *PostComment) error {
				comment.ID = "comment-uuid"
				return nil
			},
			getCommentByIDFn: func(ctx context.Context, id string) (*PostComment, error) {
				return &PostComment{
					ID:        id,
					PostID:    postID,
					Text:      commentText,
					CreatedBy: commenterID,
				}, nil
			},
		}

		notificationCreated := false
		mockNotif := &mockNotificationService{
			createNotificationFn: func(ctx context.Context, req *Notification) error {
				notificationCreated = true
				if req.UserID != postAuthor {
					t.Errorf("expected notification recipient %s, got %s", postAuthor, req.UserID)
				}
				if req.Type != "comment" {
					t.Errorf("expected notification type comment, got %s", req.Type)
				}
				return nil
			},
		}

		svc := NewCommentService(mockComment, mockPost, mockNotif)
		resp, err := svc.CreateComment(ctx, postID, &CreateCommentRequest{Text: commentText}, commenterID)
		if err != nil {
			t.Fatalf("expected nil, got %v", err)
		}
		if resp.ID != "comment-uuid" || resp.Text != commentText {
			t.Fatalf("unexpected comment response: %v", resp)
		}
		if !notificationCreated {
			t.Fatalf("expected notification to be created")
		}
	})

	t.Run("success without notification (comment by post author)", func(t *testing.T) {
		mockPost := &mockPostRepo{
			getPostByIDFn: func(ctx context.Context, id string) (*Post, error) {
				return &Post{ID: id, CreatedBy: &postAuthor}, nil
			},
		}

		mockComment := &mockCommentRepo{
			createCommentFn: func(ctx context.Context, comment *PostComment) error {
				comment.ID = "comment-uuid"
				return nil
			},
			getCommentByIDFn: func(ctx context.Context, id string) (*PostComment, error) {
				return &PostComment{
					ID:        id,
					PostID:    postID,
					Text:      "Author's own comment",
					CreatedBy: postAuthor,
				}, nil
			},
		}

		notificationCreated := false
		mockNotif := &mockNotificationService{
			createNotificationFn: func(ctx context.Context, req *Notification) error {
				notificationCreated = true
				return nil
			},
		}

		svc := NewCommentService(mockComment, mockPost, mockNotif)
		_, err := svc.CreateComment(ctx, postID, &CreateCommentRequest{Text: "Author's own comment"}, postAuthor)
		if err != nil {
			t.Fatalf("expected nil, got %v", err)
		}
		if notificationCreated {
			t.Fatalf("expected no notification to be sent when author comments on their own post")
		}
	})
}

func TestGetCommentsByPostID(t *testing.T) {
	ctx := context.Background()
	postID := "post-uuid"

	t.Run("post not found", func(t *testing.T) {
		mockPost := &mockPostRepo{
			getPostByIDFn: func(ctx context.Context, id string) (*Post, error) {
				return nil, ErrPostNotFound
			},
		}
		svc := NewCommentService(&mockCommentRepo{}, mockPost, nil)
		_, err := svc.GetCommentsByPostID(ctx, postID)
		if !errors.Is(err, ErrPostNotFound) {
			t.Fatalf("expected ErrPostNotFound, got %v", err)
		}
	})

	t.Run("success", func(t *testing.T) {
		mockPost := &mockPostRepo{
			getPostByIDFn: func(ctx context.Context, id string) (*Post, error) {
				return &Post{ID: id}, nil
			},
		}
		mockComment := &mockCommentRepo{
			getCommentsByPostIDFn: func(ctx context.Context, postID string) ([]*PostComment, error) {
				return []*PostComment{
					{ID: "c1", Text: "Comment 1"},
					{ID: "c2", Text: "Comment 2"},
				}, nil
			},
		}
		svc := NewCommentService(mockComment, mockPost, nil)
		resp, err := svc.GetCommentsByPostID(ctx, postID)
		if err != nil {
			t.Fatalf("expected nil, got %v", err)
		}
		if len(resp) != 2 || resp[0].ID != "c1" || resp[1].ID != "c2" {
			t.Fatalf("unexpected comment list: %v", resp)
		}
	})
}

func TestUpdateComment(t *testing.T) {
	ctx := context.Background()
	commentID := "comment-uuid"
	ownerID := "owner-uuid"

	t.Run("not owned by user", func(t *testing.T) {
		mockComment := &mockCommentRepo{
			getCommentByIDFn: func(ctx context.Context, id string) (*PostComment, error) {
				return &PostComment{ID: id, CreatedBy: "other-user"}, nil
			},
		}
		svc := NewCommentService(mockComment, nil, nil)
		_, err := svc.UpdateComment(ctx, validPostID, commentID, "New content", ownerID)
		if !errors.Is(err, ErrCommentNotOwned) {
			t.Fatalf("expected ErrCommentNotOwned, got %v", err)
		}
	})

	t.Run("success", func(t *testing.T) {
		currentText := "Old text"
		mockComment := &mockCommentRepo{
			getCommentByIDFn: func(ctx context.Context, id string) (*PostComment, error) {
				return &PostComment{
					ID:        id,
					Text:      currentText,
					CreatedBy: ownerID,
				}, nil
			},
			updateCommentFn: func(ctx context.Context, comment *PostComment) error {
				currentText = comment.Text
				return nil
			},
		}
		svc := NewCommentService(mockComment, nil, nil)
		resp, err := svc.UpdateComment(ctx, validPostID, commentID, "New text", ownerID)
		if err != nil {
			t.Fatalf("expected nil, got %v", err)
		}
		if resp.Text != "New text" {
			t.Fatalf("expected response text to be New text, got %s", resp.Text)
		}
	})
}

func TestDeleteComment(t *testing.T) {
	ctx := context.Background()
	commentID := "comment-uuid"
	ownerID := "owner-uuid"

	t.Run("not owned by user", func(t *testing.T) {
		mockComment := &mockCommentRepo{
			getCommentByIDFn: func(ctx context.Context, id string) (*PostComment, error) {
				return &PostComment{ID: id, CreatedBy: "other-user"}, nil
			},
		}
		svc := NewCommentService(mockComment, nil, nil)
		err := svc.DeleteComment(ctx, validPostID, commentID, ownerID, false)
		if !errors.Is(err, ErrCommentNotOwned) {
			t.Fatalf("expected ErrCommentNotOwned, got %v", err)
		}
	})

	t.Run("success", func(t *testing.T) {
		deleteCalled := false
		mockComment := &mockCommentRepo{
			getCommentByIDFn: func(ctx context.Context, id string) (*PostComment, error) {
				return &PostComment{ID: id, CreatedBy: ownerID}, nil
			},
			deleteCommentFn: func(ctx context.Context, id string) error {
				deleteCalled = true
				return nil
			},
		}
		svc := NewCommentService(mockComment, nil, nil)
		err := svc.DeleteComment(ctx, validPostID, commentID, ownerID, false)
		if err != nil {
			t.Fatalf("expected nil, got %v", err)
		}
		if !deleteCalled {
			t.Fatalf("expected deleteCommentFn to be called")
		}
	})

	t.Run("admin can delete a comment they do not own", func(t *testing.T) {
		deleteCalled := false
		mockComment := &mockCommentRepo{
			getCommentByIDFn: func(ctx context.Context, id string) (*PostComment, error) {
				return &PostComment{ID: id, CreatedBy: "other-user"}, nil
			},
			deleteCommentFn: func(ctx context.Context, id string) error {
				deleteCalled = true
				return nil
			},
		}
		svc := NewCommentService(mockComment, nil, nil)
		adminID := "admin-uuid"
		err := svc.DeleteComment(ctx, validPostID, commentID, adminID, true)
		if err != nil {
			t.Fatalf("expected nil, got %v", err)
		}
		if !deleteCalled {
			t.Fatalf("expected deleteCommentFn to be called for admin moderation delete")
		}
	})
}

func TestUpdateDeleteComment_ScopedToPost(t *testing.T) {
	ctx := context.Background()
	ownerID := "owner-uuid"
	mockComment := &mockCommentRepo{
		getCommentByIDFn: func(ctx context.Context, id string) (*PostComment, error) {
			return &PostComment{ID: id, PostID: "another-post", CreatedBy: ownerID}, nil
		},
		updateCommentFn: func(ctx context.Context, comment *PostComment) error {
			t.Fatal("UpdateComment must not run for a comment of another post")
			return nil
		},
		deleteCommentFn: func(ctx context.Context, id string) error {
			t.Fatal("DeleteComment must not run for a comment of another post")
			return nil
		},
	}
	svc := NewCommentService(mockComment, nil, nil)
	if _, err := svc.UpdateComment(ctx, validPostID, "comment-uuid", "New text", ownerID); !errors.Is(err, ErrCommentNotFound) {
		t.Fatalf("UpdateComment err = %v, want ErrCommentNotFound", err)
	}
	if err := svc.DeleteComment(ctx, validPostID, "comment-uuid", ownerID, false); !errors.Is(err, ErrCommentNotFound) {
		t.Fatalf("DeleteComment err = %v, want ErrCommentNotFound", err)
	}
	// The admin bypass only skips the owner check, never the post scope.
	if err := svc.DeleteComment(ctx, validPostID, "comment-uuid", "admin-uuid", true); !errors.Is(err, ErrCommentNotFound) {
		t.Fatalf("admin DeleteComment err = %v, want ErrCommentNotFound", err)
	}
}
