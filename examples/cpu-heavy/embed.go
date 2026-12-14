// Package cpuheavy provides the built-in synthetic CPU candidate.
package cpuheavy

import _ "embed"

// Source is the Rust implementation compiled by the built-in CPU demo.
//
//go:embed candidate.rs
var Source []byte
