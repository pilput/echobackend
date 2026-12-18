package database

import "testing"

func TestEscapeLike(t *testing.T) {
	if got, want := EscapeLike(`100%_a\b`), `100\%\_a\\b`; got != want {
		t.Errorf("EscapeLike = %q, want %q", got, want)
	}
}
