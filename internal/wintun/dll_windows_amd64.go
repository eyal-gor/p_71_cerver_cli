package wintun

import "embed"

//go:embed dll/amd64
var dllFS embed.FS

const dllPath = "dll/amd64/wintun.dll"
