// Package guildref is the shared, read-only view of a guild that other modules
// embed in their own models and responses, and the description of what a user
// may do in one. It lets them work with guilds without importing the guilds
// module, which owns the rules.
package guildref

import "gorm.io/gorm"

// Ref is a GORM projection of the guilds table for preloading relations,
// e.g. `Guild *guildref.Ref gorm:"foreignKey:GuildID"`.
type Ref struct {
	ID        string `gorm:"type:uuid;primaryKey"`
	Name      string
	Slug      string
	AvatarURL *string
	IsPublic  bool
}

// TableName maps Ref onto the guilds table.
func (Ref) TableName() string {
	return "guilds"
}

// Brief is the public guild summary embedded in API responses.
type Brief struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Slug      string  `json:"slug"`
	AvatarURL *string `json:"avatar_url"`
}

// ToBrief converts a preloaded Ref. It yields nil for a nil or zero Ref and for
// a private guild, whose existence must not leak through public content.
func ToBrief(g *Ref) *Brief {
	if g == nil || g.ID == "" || !g.IsPublic {
		return nil
	}
	return &Brief{ID: g.ID, Name: g.Name, Slug: g.Slug, AvatarURL: g.AvatarURL}
}

// PreloadBrief limits a guild preload to the columns ToBrief needs.
func PreloadBrief(db *gorm.DB) *gorm.DB {
	return db.Select("id", "name", "slug", "avatar_url", "is_public")
}

// Access is what one user may do in one guild. The zero value stands for a
// guild that does not exist: nothing is visible and nothing is allowed.
type Access struct {
	GuildID  string
	IsPublic bool
	IsMember bool
	// CanPublish allows putting a post under the guild's name.
	CanPublish bool
	// CanManagePosts allows removing other people's posts from the guild.
	CanManagePosts bool
}

// IsVisible reports whether the user may know the guild exists.
func (a Access) IsVisible() bool {
	return a.IsPublic || a.IsMember
}
