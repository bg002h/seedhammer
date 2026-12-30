//go:build refugium && debug

package gui

// The Refugium build takes no input but the touch screen's, and the debug build
// takes key presses over USB. This line does not compile, so that no build is
// both.
var _ = tagsRefugiumAndDebugAreNotBuiltTogether
