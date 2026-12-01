//go:build windows && !amd64 && !arm64

package wintun

import "embed"

var dllFS embed.FS // no built-in copy for this architecture

const dllPath = "wintun.dll"
