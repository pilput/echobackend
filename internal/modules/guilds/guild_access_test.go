package guilds

import (
	"testing"

	"echobackend/internal/core/guildref"
)

func TestAccessFor(t *testing.T) {
	member := func(role string) *GuildMember { return &GuildMember{Role: role} }

	tests := []struct {
		name       string
		isPublic   bool
		member     *GuildMember
		canPublish bool
		canManage  bool
		visible    bool
	}{
		{"public, stranger", true, nil, false, false, true},
		{"public, member", true, member(GuildRoleMember), false, false, true},
		{"public, admin", true, member(GuildRoleAdmin), true, true, true},
		{"public, owner", true, member(GuildRoleOwner), true, true, true},
		{"private, stranger", false, nil, false, false, false},
		{"private, member", false, member(GuildRoleMember), false, false, true},
		{"private, owner", false, member(GuildRoleOwner), false, true, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := accessFor(&Guild{ID: "g1", IsPublic: tc.isPublic}, tc.member)

			if got.CanPublish != tc.canPublish || got.CanManagePosts != tc.canManage || got.IsVisible() != tc.visible {
				t.Fatalf("got publish=%v manage=%v visible=%v", got.CanPublish, got.CanManagePosts, got.IsVisible())
			}
		})
	}

	if zero := (guildref.Access{}); zero.IsVisible() || zero.CanPublish || zero.CanManagePosts {
		t.Fatal("the zero Access must grant nothing")
	}
}
