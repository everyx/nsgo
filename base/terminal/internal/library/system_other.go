//go:build !(linux && !android)

package library

// systemLibrary reports no system fallback outside Linux (Android,
// whose package contract places the library beside libnsgo.so, included).
// Tests may replace it.
var systemLibrary = func() (string, bool) { return "", false }
