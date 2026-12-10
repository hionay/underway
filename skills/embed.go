// Package skills holds the Claude Code skills plandeck's actions call.
package skills

import "embed"

// FS holds <name>/SKILL.md for each skill.
//
//go:embed */SKILL.md
var FS embed.FS
