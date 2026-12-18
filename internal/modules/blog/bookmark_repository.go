package blog

import (
	"context"
	"echobackend/internal/core/userref"
	"errors"
	"fmt"

	"gorm.io/gorm"
)

type BookmarkRepository interface {
	FindBookmarkByUserAndPost(ctx context.Context, userID, postID string) (*PostBookmark, error)
	FindBookmarkByID(ctx context.Context, id, userID string) (*PostBookmark, error)
	// CreateBookmark returns ErrAlreadyBookmarked when the user already
	// bookmarked the post.
	CreateBookmark(ctx context.Context, bookmark *PostBookmark) error
	DeleteBookmark(ctx context.Context, id string) error
	UpdateBookmark(ctx context.Context, bookmark *PostBookmark) error
	GetBookmarksByUser(ctx context.Context, userID string, folderID *string, limit, offset int) ([]*PostBookmark, int64, error)
	FindFolderByID(ctx context.Context, id, userID string) (*BookmarkFolder, error)
	CreateFolder(ctx context.Context, folder *BookmarkFolder) error
	UpdateFolder(ctx context.Context, folder *BookmarkFolder) error
	DeleteFolder(ctx context.Context, id, userID string) error
	GetFoldersByUser(ctx context.Context, userID string) ([]*BookmarkFolder, error)
}

type bookmarkRepository struct {
	db *gorm.DB
}

func NewBookmarkRepository(db *gorm.DB) BookmarkRepository {
	return &bookmarkRepository{db: db}
}

func (r *bookmarkRepository) FindBookmarkByUserAndPost(ctx context.Context, userID, postID string) (*PostBookmark, error) {
	var bookmark PostBookmark
	err := r.db.WithContext(ctx).
		Preload("Post").
		Preload("Post.User", userref.PreloadBrief).
		Preload("Folder").
		Where("user_id = ? AND post_id = ?", userID, postID).
		First(&bookmark).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrBookmarkNotFound
		}
		return nil, fmt.Errorf("failed to find bookmark by user and post: %w", err)
	}
	if err := r.loadFolderCounts(ctx, []*PostBookmark{&bookmark}); err != nil {
		return nil, err
	}
	return &bookmark, nil
}

func (r *bookmarkRepository) FindBookmarkByID(ctx context.Context, id, userID string) (*PostBookmark, error) {
	var bookmark PostBookmark
	err := r.db.WithContext(ctx).
		Preload("Post").
		Preload("Post.User", userref.PreloadBrief).
		Preload("Folder").
		Where("id = ? AND user_id = ?", id, userID).
		First(&bookmark).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrBookmarkNotFound
		}
		return nil, fmt.Errorf("failed to find bookmark: %w", err)
	}
	if err := r.loadFolderCounts(ctx, []*PostBookmark{&bookmark}); err != nil {
		return nil, err
	}
	return &bookmark, nil
}

func (r *bookmarkRepository) CreateBookmark(ctx context.Context, bookmark *PostBookmark) error {
	if err := r.db.WithContext(ctx).Create(bookmark).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return ErrAlreadyBookmarked
		}
		return fmt.Errorf("failed to create bookmark: %w", err)
	}
	return nil
}

func (r *bookmarkRepository) DeleteBookmark(ctx context.Context, id string) error {
	result := r.db.WithContext(ctx).Delete(&PostBookmark{}, "id = ?", id)
	if result.Error != nil {
		return fmt.Errorf("failed to delete bookmark: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrBookmarkNotFound
	}
	return nil
}

func (r *bookmarkRepository) UpdateBookmark(ctx context.Context, bookmark *PostBookmark) error {
	result := r.db.WithContext(ctx).Save(bookmark)
	if result.Error != nil {
		return fmt.Errorf("failed to update bookmark: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrBookmarkNotFound
	}
	return nil
}

func (r *bookmarkRepository) GetBookmarksByUser(ctx context.Context, userID string, folderID *string, limit, offset int) ([]*PostBookmark, int64, error) {
	var bookmarks []*PostBookmark
	var total int64

	// Bookmarks of posts a moderator has hidden stay in the table (they reappear
	// if the post is unhidden) but are left out of the list.
	query := r.db.WithContext(ctx).Model(&PostBookmark{}).
		Where("user_id = ?", userID).
		Where("post_id NOT IN (SELECT id FROM posts WHERE hidden_at IS NOT NULL)")
	if folderID != nil {
		if *folderID == "" {
			query = query.Where("folder_id IS NULL")
		} else {
			query = query.Where("folder_id = ?", *folderID)
		}
	}

	if err := query.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("failed to count bookmarks: %w", err)
	}

	err := query.
		Preload("Post").
		Preload("Post.User", userref.PreloadBrief).
		Preload("Folder").
		Order("created_at DESC").
		Limit(limit).
		Offset(offset).
		Find(&bookmarks).Error
	if err != nil {
		return nil, 0, fmt.Errorf("failed to fetch bookmarks: %w", err)
	}
	if err := r.loadFolderCounts(ctx, bookmarks); err != nil {
		return nil, 0, err
	}

	return bookmarks, total, nil
}

// loadFolderCounts fills Folder.BookmarkCount on each bookmark's preloaded
// folder with the folder's real bookmark total (one grouped COUNT query), so
// the nested folder in a bookmark response does not report 0.
func (r *bookmarkRepository) loadFolderCounts(ctx context.Context, bookmarks []*PostBookmark) error {
	ids := make([]string, 0, len(bookmarks))
	seen := make(map[string]struct{}, len(bookmarks))
	for _, b := range bookmarks {
		if b == nil || b.Folder == nil || b.Folder.ID == "" {
			continue
		}
		if _, ok := seen[b.Folder.ID]; ok {
			continue
		}
		seen[b.Folder.ID] = struct{}{}
		ids = append(ids, b.Folder.ID)
	}
	if len(ids) == 0 {
		return nil
	}

	var rows []struct {
		FolderID string
		Count    int64
	}
	if err := r.db.WithContext(ctx).Model(&PostBookmark{}).
		Select("folder_id, COUNT(*) AS count").
		Where("folder_id IN ?", ids).
		Group("folder_id").
		Scan(&rows).Error; err != nil {
		return fmt.Errorf("failed to count folder bookmarks: %w", err)
	}

	counts := make(map[string]int64, len(rows))
	for _, row := range rows {
		counts[row.FolderID] = row.Count
	}
	for _, b := range bookmarks {
		if b == nil || b.Folder == nil || b.Folder.ID == "" {
			continue
		}
		n := counts[b.Folder.ID]
		b.Folder.BookmarkCount = &n
	}
	return nil
}

func (r *bookmarkRepository) FindFolderByID(ctx context.Context, id, userID string) (*BookmarkFolder, error) {
	var folder BookmarkFolder
	err := r.db.WithContext(ctx).
		Preload("PostBookmarks").
		Where("id = ? AND user_id = ?", id, userID).
		First(&folder).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrBookmarkFolderNotFound
		}
		return nil, fmt.Errorf("failed to find bookmark folder: %w", err)
	}
	return &folder, nil
}

func (r *bookmarkRepository) CreateFolder(ctx context.Context, folder *BookmarkFolder) error {
	if err := r.db.WithContext(ctx).Create(folder).Error; err != nil {
		return fmt.Errorf("failed to create bookmark folder: %w", err)
	}
	return nil
}

func (r *bookmarkRepository) UpdateFolder(ctx context.Context, folder *BookmarkFolder) error {
	result := r.db.WithContext(ctx).Save(folder)
	if result.Error != nil {
		return fmt.Errorf("failed to update bookmark folder: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrBookmarkFolderNotFound
	}
	return nil
}

func (r *bookmarkRepository) DeleteFolder(ctx context.Context, id, userID string) error {
	result := r.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).Delete(&BookmarkFolder{})
	if result.Error != nil {
		return fmt.Errorf("failed to delete bookmark folder: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrBookmarkFolderNotFound
	}
	return nil
}

func (r *bookmarkRepository) GetFoldersByUser(ctx context.Context, userID string) ([]*BookmarkFolder, error) {
	var folders []*BookmarkFolder
	err := r.db.WithContext(ctx).
		Preload("PostBookmarks").
		Where("user_id = ?", userID).
		Order("created_at DESC").
		Find(&folders).Error
	if err != nil {
		return nil, fmt.Errorf("failed to fetch bookmark folders: %w", err)
	}
	return folders, nil
}
