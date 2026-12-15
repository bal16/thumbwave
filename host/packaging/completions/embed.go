// Package completions embeds canonical shell completion scripts for thumbwavectl.
package completions

import _ "embed"

// ThumbwavectlBash is the bash completion script for thumbwavectl.
//
//go:embed thumbwavectl.bash
var ThumbwavectlBash string

// ThumbwavectlZsh is the zsh completion script for thumbwavectl.
//
//go:embed _thumbwavectl
var ThumbwavectlZsh string
