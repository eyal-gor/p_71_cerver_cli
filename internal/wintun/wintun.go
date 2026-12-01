// Package wintun puts wintun.dll (the Windows network-interface driver
// WireGuard uses, from wintun.net, signed by WireGuard LLC) next to the
// program, where wireguard-go loads it from.
//
// Release builds carry the DLL inside cerver.exe: scripts/wintun.sh fetches
// the official zip, checks its SHA-256 and drops the DLL for each
// architecture into dll/<arch>/ before `go build`. A build without it
// (a plain `go build` on a laptop) still works when wintun.dll is already
// next to cerver.exe.
package wintun

// Version is the Wintun release scripts/wintun.sh fetches.
const Version = "0.14.1"
