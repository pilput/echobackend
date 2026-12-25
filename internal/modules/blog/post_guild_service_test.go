package blog

import (
	"context"
	"errors"
	"testing"

	"echobackend/internal/core/guildref"
)

const testGuildID = "0199a000-0000-7000-8000-000000000001"

// stubGuildAccess gives every lookup the same answer.
type stubGuildAccess struct{ access guildref.Access }

func (s stubGuildAccess) ByID(context.Context, string, string) (guildref.Access, error) {
	return s.access, nil
}

func (s stubGuildAccess) BySlug(context.Context, string, string) (guildref.Access, error) {
	return s.access, nil
}

// spyPostGuildRepo records whether anything was written or read.
type spyPostGuildRepo struct{ calls int }

func (r *spyPostGuildRepo) ListPublicByGuild(context.Context, string, int, int) ([]*Post, int64, error) {
	r.calls++
	return nil, 0, nil
}

func (r *spyPostGuildRepo) SetGuild(context.Context, string, string, *string) error {
	r.calls++
	return nil
}

func (r *spyPostGuildRepo) RemoveFromGuild(context.Context, string, string) error {
	r.calls++
	return nil
}

func TestPostGuildServicePermissions(t *testing.T) {
	ctx := context.Background()
	publicStranger := guildref.Access{GuildID: testGuildID, IsPublic: true}
	privateStranger := guildref.Access{GuildID: testGuildID}

	tests := []struct {
		name   string
		access guildref.Access
		run    func(PostGuildService) error
		want   error
	}{
		{"publish without permission", publicStranger, func(s PostGuildService) error {
			return s.PublishToGuild(ctx, validPostID, validUserID, testGuildID)
		}, ErrGuildPublishForbidden},
		{"list a private guild", privateStranger, func(s PostGuildService) error {
			_, _, err := s.ListGuildPosts(ctx, "g", 10, 0)
			return err
		}, ErrGuildNotFound},
		{"remove as a non-manager", publicStranger, func(s PostGuildService) error {
			return s.RemoveFromGuild(ctx, "g", validPostID, validUserID)
		}, ErrGuildManageForbidden},
		{"remove from a hidden guild", privateStranger, func(s PostGuildService) error {
			return s.RemoveFromGuild(ctx, "g", validPostID, validUserID)
		}, ErrGuildNotFound},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &spyPostGuildRepo{}

			err := tc.run(NewPostGuildService(repo, stubGuildAccess{tc.access}))

			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if repo.calls != 0 {
				t.Fatal("repository must not be touched")
			}
		})
	}

	t.Run("withdraw needs no guild permission", func(t *testing.T) {
		repo := &spyPostGuildRepo{}

		if err := NewPostGuildService(repo, stubGuildAccess{}).WithdrawFromGuild(ctx, validPostID, validUserID); err != nil {
			t.Fatal(err)
		}
		if repo.calls != 1 {
			t.Fatal("expected the post to be detached")
		}
	})
}

func TestPostServiceGuildRules(t *testing.T) {
	ctx := context.Background()
	owner, guildID, published, unpublished := validUserID, testGuildID, true, false
	guildPost := &mockPostRepo{
		getPostByIDFn: func(context.Context, string) (*Post, error) {
			return &Post{ID: validPostID, CreatedBy: &owner, GuildID: &guildID}, nil
		},
		updatePostFn: func(context.Context, string, map[string]any) (*Post, error) {
			return &Post{ID: validPostID}, nil
		},
	}
	// The author no longer has the right to publish as the guild.
	svc := NewPostService(guildPost, nil, nil, nil, stubGuildAccess{})

	t.Run("create is refused", func(t *testing.T) {
		req := &CreatePostRequest{Title: "A guild announcement", Slug: "guild-announcement", Body: "Something worth reading here.", GuildID: testGuildID}

		if _, err := svc.CreatePost(ctx, req, validUserID); !errors.Is(err, ErrGuildPublishForbidden) {
			t.Fatalf("err = %v", err)
		}
	})
	for name, req := range map[string]*UpdatePostRequest{
		"editing content is refused": {Title: "A new guild title"},
		"republishing is refused":    {Published: &published},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := svc.UpdateMyPost(ctx, validPostID, validUserID, req); !errors.Is(err, ErrGuildPublishForbidden) {
				t.Fatalf("err = %v", err)
			}
		})
	}
	t.Run("unpublishing is allowed", func(t *testing.T) {
		if _, err := svc.UpdateMyPost(ctx, validPostID, validUserID, &UpdatePostRequest{Published: &unpublished}); err != nil {
			t.Fatal(err)
		}
	})
}
