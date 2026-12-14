package library

import _ "embed"

// Keep the prebuilt library's notices when apps vendor this package.
//
//go:embed LICENSE
var _ string

// SystemSONAME is the SONAME a Linux system libghostty-vt package
// installs, and the name terminal.Load falls back to when Find fails.
const SystemSONAME = "libghostty-vt.so.1"

// SystemLibrary returns the system library terminal.Load falls back to
// when Find fails: on Linux the bare SystemSONAME, which the
// dynamic loader resolves; elsewhere nothing.
func SystemLibrary() (string, bool) { return systemLibrary() }
