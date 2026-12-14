// Package httpservices contains the checked-in HTTP demo sources.
package httpservices

import "embed"

//go:embed go/main.go python/server.py node/server.js rust/main.rs fixtures/valid.json go.json python.json node.json
var Files embed.FS
