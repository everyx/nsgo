//go:build linux && !android

package library

// systemLibrary reports the system libghostty-vt SONAME terminal.Load
// falls back to on Linux when Find fails. Tests may replace it. There
// is no arch gate: the loader's SONAME search is arch-aware, and
// terminal.Load's Supported gate already stops unsupported Linux
// arches before this is reached.
var systemLibrary = func() (string, bool) { return SystemSONAME, true }
