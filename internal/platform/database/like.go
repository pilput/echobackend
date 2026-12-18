package database

import "strings"

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// EscapeLike neutralises the LIKE wildcards in user input so that a search for
// "100%" does not match everything. Postgres uses backslash as the default
// LIKE escape character.
func EscapeLike(s string) string {
	return likeEscaper.Replace(s)
}
