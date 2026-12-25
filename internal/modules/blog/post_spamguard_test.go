package blog

import (
	"context"
	"errors"
	"testing"
)

// The repo mock panics on any unstubbed call, so these tests also prove the
// spam guard runs before any tag resolution or database write.
func TestPostService_CreatePost_RejectsSpam(t *testing.T) {
	svc := NewPostService(&mockPostRepo{}, &mockTagService{}, nil, nil, nil)

	spam := []CreatePostRequest{
		{
			Title: "Situs gacor terpercaya",
			Slug:  "situs-gacor-terpercaya",
			Body:  "Daftar sekarang dan klaim bonus maxwin setiap hari.",
		},
		{
			Title: "Referensi bagus",
			Slug:  "referensi-bagus",
			Body:  "Baca di https://a.example, https://b.example dan https://c.example untuk detailnya.",
		},
	}
	for i, req := range spam {
		if _, err := svc.CreatePost(context.Background(), &req, validUserID); !errors.Is(err, ErrPostSpamRejected) {
			t.Errorf("case %d: err = %v, want ErrPostSpamRejected", i, err)
		}
	}
}

func TestPostService_CreatePost_AllowsCleanPost(t *testing.T) {
	repo := &mockPostRepo{
		createPostWithTagsFn: func(ctx context.Context, post *Post, tags []Tag) (*Post, error) {
			return post, nil
		},
	}
	tags := &mockTagService{
		findOrCreateByNameFn: func(ctx context.Context, name string) (*Tag, error) {
			return &Tag{Name: name}, nil
		},
	}
	svc := NewPostService(repo, tags, nil, nil, nil)

	req := &CreatePostRequest{
		Title: "How I built my first API",
		Slug:  "how-i-built-my-first-api",
		Body:  "A genuine write-up with one link to https://example.com/docs for reference.",
		Tags:  []string{"golang"},
	}
	if _, err := svc.CreatePost(context.Background(), req, validUserID); err != nil {
		t.Fatalf("CreatePost returned error: %v", err)
	}
}

func TestPostService_UpdatePost_RejectsSpam(t *testing.T) {
	svc := NewPostService(&mockPostRepo{}, &mockTagService{}, nil, nil, nil)

	req := &UpdatePostRequest{Body: "Info rtp live 98% malam ini, join sekarang"}
	if _, err := svc.UpdatePost(context.Background(), validPostID, req); !errors.Is(err, ErrPostSpamRejected) {
		t.Fatalf("err = %v, want ErrPostSpamRejected", err)
	}
	if _, err := svc.UpdateMyPost(context.Background(), validPostID, validUserID, req); !errors.Is(err, ErrPostSpamRejected) {
		t.Fatalf("err = %v, want ErrPostSpamRejected", err)
	}
}
