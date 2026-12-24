//go:build js

// Command emu runs the SeedHammer II firmware GUI in a browser.
//
// It is a GOOS=js build of seedhammer.com/gui -- the shipped screens, the
// shipped flows, the shipped engraving planner -- against a canvas instead of
// an LCD. Nothing above cmd/emu is emulated or reimplemented, so what it draws
// is what the machine draws.
//
// Build and serve:
//
//	./cmd/emu/build.sh && (cd cmd/emu && python3 -m http.server 8080)
//
// The page's buttons stand in for picotool: Load sealed region takes a
// 65,536-byte MNEMBLOB region image, Erase sealed region leaves that region
// blank, and Load systemwide payload takes the file `me sysw pack` wrote. Each
// restarts the emulated device. A loaded file is held in the tab's memory only;
// closing the tab drops it.
//
// What it is NOT: an engraver. cmd/emu/engraver.go accepts the step stream and
// discards it, so the emulator qualifies the interface around engraving and
// says nothing about what steel comes out. For that, cut a plate -- or render
// one headlessly with cmd/plateview.
package main

import (
	"fmt"

	"seedhammer.com/gui"
)

// Version is set by the Go linker with -ldflags='-X main.Version=...', as the
// firmware's own is. Left empty it reads "emu" on the info screen.
var Version string

func main() {
	ver := Version
	if ver == "" {
		ver = "emu"
	}
	// Printed once, to the browser console, before the GUI takes over the
	// canvas: sealed_test_payload.go's blob is what makes the Sealed Payload
	// menu entry appear, and this is the one fixed passphrase that opens it.
	fmt.Println("==================================================================")
	fmt.Println("SeedHammer II emulator: built-in TEST sealed payload present.")
	fmt.Println("Open \"Sealed Payload\" from the start screen and type this passphrase:")
	fmt.Println()
	fmt.Println("    " + sealedTestPassphrase)
	fmt.Println()
	fmt.Println("Test data only (mnemonic-engrave seal_vectors.json Vector F) -- never")
	fmt.Println("anyone's funds. See cmd/emu/sealed_test_payload.go for provenance.")
	fmt.Println()
	fmt.Println("window.shToolpath decodes the step stream this emulator would have")
	fmt.Println("sent to the machine -- reset()/summary()/path()/svg(). Cut a plate")
	fmt.Println("twice, once straight through and once with Back mid-cut followed by")
	fmt.Println("hold-to-resume, and compare summary().digest: equal digests mean the")
	fmt.Println("resumed plate follows the same motion. See cmd/emu/toolpath_js.go.")
	fmt.Println("==================================================================")
	p := newPlatform()
	for boot := true; boot; boot = p.boot() {
		for range gui.Run(p, ver) {
			if p.restarting {
				break
			}
		}
	}
	// gui.Run returning means the GUI asked to stop. In a browser there is
	// nothing to exit to, so park forever rather than letting the Go runtime
	// report "all goroutines are asleep" as a crash.
	select {}
}
