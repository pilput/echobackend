package dto

import (
	"strings"
	"testing"
)

func TestParseUserRoleFilter(t *testing.T) {
	for in, want := range map[string]UserRoleFilter{
		"": UserRoleFilterAll, "all": UserRoleFilterAll, "admin": UserRoleFilterAdmin, "user": UserRoleFilterUser,
	} {
		if got, err := ParseUserRoleFilter(in); err != nil || got != want {
			t.Errorf("ParseUserRoleFilter(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := ParseUserRoleFilter("Admin"); err == nil {
		t.Error("expected an error for an unknown role")
	}
}

func TestParseUserSearch(t *testing.T) {
	if got, err := ParseUserSearch("  bob "); err != nil || got != "bob" {
		t.Errorf("got %q, %v", got, err)
	}
	// The cap counts characters, not bytes.
	if _, err := ParseUserSearch(strings.Repeat("é", MaxUserSearchLength)); err != nil {
		t.Errorf("at the cap: %v", err)
	}
	if _, err := ParseUserSearch(strings.Repeat("a", MaxUserSearchLength+1)); err == nil {
		t.Error("expected an error over the cap")
	}
}
