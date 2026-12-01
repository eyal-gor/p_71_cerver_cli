package wintun

import "embed"

//go:embed dll/arm64
var dllFS embed.FS

const dllPath = "dll/arm64/wintun.dll"
