package repository

import (
	"context"
	"errors"
	"fmt"

	apperrors "echobackend/internal/apperror"
	"echobackend/internal/dto"
	"echobackend/internal/model"
	"echobackend/internal/platform/database"

	"gorm.io/gorm"
)

type UserRepository interface {
	Create(ctx context.Context, user *model.User) error
	GetByID(ctx context.Context, id string, deletedOnly bool) (*model.User, error)
	GetUsers(ctx context.Context, offset int, limit int, filter dto.UserListFilter, orderBy dto.UserListOrder, orderDesc bool) ([]*model.User, int64, error)
	GetUsersByEmail(ctx context.Context, email string) ([]*model.User, error)
	GetUsersForSitemap(ctx context.Context, limit int) ([]*dto.SitemapUser, error)
	GetByEmail(ctx context.Context, email string) (*model.User, error)
	GetByUsername(ctx context.Context, username string) (*model.User, error)
	Update(ctx context.Context, user *model.User) error
	SoftDeleteByID(ctx context.Context, id string) error
	RestoreByID(ctx context.Context, id string) error
	Exists(ctx context.Context, email string) (bool, error)
	CheckUserByUsername(ctx context.Context, username string) error
}

type userRepository struct {
	db *gorm.DB
}

func NewUserRepository(db *gorm.DB) UserRepository {
	return &userRepository{db: db}
}

func (r *userRepository) CheckUserByUsername(ctx context.Context, username string) error {
	var exists bool
	err := r.db.WithContext(ctx).Model(&model.User{}).
		Select("1").
		Where("username = ?", username).
		Limit(1).
		Scan(&exists).Error
	if err != nil {
		return err
	}
	if exists {
		return apperrors.ErrUserExists
	}
	return nil
}

func (r *userRepository) Create(ctx context.Context, user *model.User) error {
	exists, err := r.Exists(ctx, user.Email)
	if err != nil {
		return fmt.Errorf("failed to check user existence: %w", err)
	}
	if exists {
		return apperrors.ErrUserExists
	}

	result := r.db.WithContext(ctx).Create(user)
	return result.Error
}

func (r *userRepository) Update(ctx context.Context, user *model.User) error {
	result := r.db.WithContext(ctx).Model(user).
		Select("Email", "FirstName", "LastName", "Username", "IsSuperAdmin", "Password", "LastLoggedAt", "Image").
		Where("id = ?", user.ID).
		Updates(user)

	if result.Error != nil {
		return fmt.Errorf("failed to update user: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return apperrors.ErrUserNotFound
	}
	return nil
}

func (r *userRepository) GetByID(ctx context.Context, id string, deletedOnly bool) (*model.User, error) {
	var user model.User
	query := r.db.WithContext(ctx).Preload("Profile").Where("id = ?", id)
	if deletedOnly {
		query = query.Unscoped().Where("deleted_at IS NOT NULL")
	}
	err := query.First(&user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrUserNotFound
		}
		return nil, fmt.Errorf("failed to get user: %w", err)
	}
	return &user, nil
}

// filterUsers is the WHERE part of GetUsers.
func (r *userRepository) filterUsers(ctx context.Context, filter dto.UserListFilter) *gorm.DB {
	query := r.db.WithContext(ctx).Model((*model.User)(nil))
	switch filter.Deleted {
	case dto.UserDeletedFilterOnly:
		query = query.Unscoped().Where("deleted_at IS NOT NULL")
	case dto.UserDeletedFilterAll:
		query = query.Unscoped()
	}
	switch filter.Role {
	case dto.UserRoleFilterAdmin:
		query = query.Where("is_super_admin = TRUE")
	case dto.UserRoleFilterUser:
		// is_super_admin is nullable: NULL counts as a regular user.
		query = query.Where("is_super_admin IS NOT TRUE")
	}
	if filter.Search != "" {
		pattern := "%" + database.EscapeLike(filter.Search) + "%"
		query = query.Where("(username ILIKE ? OR email ILIKE ? OR first_name ILIKE ? OR last_name ILIKE ?)",
			pattern, pattern, pattern, pattern)
	}
	return query
}

func (r *userRepository) GetUsers(ctx context.Context, offset, limit int, filter dto.UserListFilter, orderBy dto.UserListOrder, orderDesc bool) ([]*model.User, int64, error) {
	var users []*model.User
	var totalCount int64

	if offset < 0 {
		return nil, 0, errors.New("offset cannot be negative")
	}
	if limit <= 0 || limit > 100 {
		return nil, 0, errors.New("limit must be between 1 and 100")
	}

	query := r.filterUsers(ctx, filter)

	if err := query.Count(&totalCount).Error; err != nil {
		return nil, 0, fmt.Errorf("failed to count users: %w", err)
	}

	findQuery := query.Offset(offset).Limit(limit)
	direction := "DESC"
	if !orderDesc {
		direction = "ASC"
	}
	// NULLS LAST so users who never logged in stay at the bottom
	// regardless of direction (Postgres defaults to NULLS FIRST on DESC).
	switch orderBy {
	case dto.UserListOrderLastLogged, dto.UserListOrderUsername, dto.UserListOrderEmail:
		findQuery = findQuery.Order(string(orderBy) + " " + direction + " NULLS LAST")
	default:
		if filter.Deleted == dto.UserDeletedFilterOnly {
			findQuery = findQuery.Order("deleted_at DESC")
		} else {
			findQuery = findQuery.Order("created_at " + direction + " NULLS LAST")
		}
	}

	err := findQuery.Find(&users).Error
	if err != nil {
		return nil, 0, fmt.Errorf("failed to get users: %w", err)
	}

	return users, totalCount, nil
}

// GetUsersForSitemap lists only users with at least one visible post, so
// accounts that never published are not enumerable. updated_at also moves when
// a new post is published, since the profile page lists posts.
func (r *userRepository) GetUsersForSitemap(ctx context.Context, limit int) ([]*dto.SitemapUser, error) {
	users := make([]*dto.SitemapUser, 0)
	err := r.db.WithContext(ctx).Model((*model.User)(nil)).
		Select("users.username, users.created_at, GREATEST(users.updated_at, MAX(posts.created_at)) AS updated_at").
		Joins("INNER JOIN posts ON posts.created_by = users.id").
		Where("users.username IS NOT NULL AND users.username <> ''").
		Where("posts.published = ? AND posts.hidden_at IS NULL", true).
		Group("users.id, users.username, users.created_at, users.updated_at").
		Order("users.username ASC").
		Limit(limit).
		Find(&users).Error
	if err != nil {
		return nil, fmt.Errorf("failed to get users for sitemap: %w", err)
	}
	return users, nil
}

func (r *userRepository) GetUsersByEmail(ctx context.Context, email string) ([]*model.User, error) {
	var users []*model.User
	err := r.db.WithContext(ctx).Where("LOWER(email) = LOWER(?)", email).Find(&users).Error
	if err != nil {
		return nil, fmt.Errorf("failed to get users by email: %w", err)
	}
	return users, nil
}

func (r *userRepository) SoftDeleteByID(ctx context.Context, id string) error {
	result := r.db.WithContext(ctx).Where("id = ?", id).Delete(&model.User{})
	if result.Error != nil {
		return fmt.Errorf("failed to soft delete user: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return apperrors.ErrUserNotFound
	}
	return nil
}

func (r *userRepository) RestoreByID(ctx context.Context, id string) error {
	var user model.User
	err := r.db.WithContext(ctx).Unscoped().
		Where("id = ? AND deleted_at IS NOT NULL", id).
		First(&user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperrors.ErrUserNotFound
		}
		return fmt.Errorf("failed to get deleted user: %w", err)
	}

	var emailTaken bool
	err = r.db.WithContext(ctx).Model(&model.User{}).
		Select("1").
		Where("LOWER(email) = LOWER(?) AND id != ?", user.Email, id).
		Limit(1).
		Scan(&emailTaken).Error
	if err != nil {
		return fmt.Errorf("failed to check email conflict: %w", err)
	}
	if emailTaken {
		return apperrors.ErrUserExists
	}

	if user.Username != nil && *user.Username != "" {
		var usernameTaken bool
		err = r.db.WithContext(ctx).Model(&model.User{}).
			Select("1").
			Where("username = ? AND id != ?", *user.Username, id).
			Limit(1).
			Scan(&usernameTaken).Error
		if err != nil {
			return fmt.Errorf("failed to check username conflict: %w", err)
		}
		if usernameTaken {
			return apperrors.ErrUserExists
		}
	}

	result := r.db.WithContext(ctx).Unscoped().Model(&user).Update("deleted_at", nil)
	if result.Error != nil {
		return fmt.Errorf("failed to restore user: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return apperrors.ErrUserNotFound
	}
	return nil
}

func (r *userRepository) Exists(ctx context.Context, email string) (bool, error) {
	var exists bool
	err := r.db.WithContext(ctx).Model((*model.User)(nil)).
		Select("1").
		Where("LOWER(email) = LOWER(?)", email).
		Limit(1).
		Scan(&exists).Error
	if err != nil {
		return false, fmt.Errorf("failed to check user existence: %w", err)
	}
	return exists, nil
}

func (r *userRepository) GetByEmail(ctx context.Context, email string) (*model.User, error) {
	var user model.User
	err := r.db.WithContext(ctx).Where("LOWER(email) = LOWER(?)", email).First(&user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrUserNotFound
		}
		return nil, fmt.Errorf("failed to get user by email: %w", err)
	}
	return &user, nil
}

func (r *userRepository) GetByUsername(ctx context.Context, username string) (*model.User, error) {
	var user model.User
	err := r.db.WithContext(ctx).Preload("Profile").Where("username = ?", username).First(&user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrUserNotFound
		}
		return nil, fmt.Errorf("failed to get user by username: %w", err)
	}
	return &user, nil
}
