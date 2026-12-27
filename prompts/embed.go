// Package prompts embeds the immutable built-in agent prompt assets.
//
// The embedded filesystem is the only source of built-in system prompts and
// output contracts. It is read-only at runtime: changing a prompt requires a
// new version directory and a manifest update.
package prompts

import (
	"embed"
	"io/fs"
)

//go:embed agents
var embedded embed.FS

// FS returns the read-only filesystem that contains the built-in agent assets.
// The returned tree is rooted at the agents directory.
func FS() fs.FS {
	return embedded
}
