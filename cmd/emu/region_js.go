//go:build js

package main

import (
	"syscall/js"

	"seedhammer.com/seal"
)

// installRegionAPI exposes the flash regions to the page (region.go).
//
//	shSealedRegion.load(name, bytes)  bytes: a Uint8Array, a whole region image.
//	                                  Returns "" or why it was refused
//	shSealedRegion.erase()            leave the region blank
//	shSealedRegion.status()           the page's status line
//	shSyswRegion.status()             likewise; window.shSysw writes that region
//	shRestart()                       end the session and boot again
//
// load and erase restart by themselves: the machine's sealed region cannot
// change while the GUI runs (writing it needs picotool and a reboot), and gui
// looks for a payload only at boot.
func installRegionAPI(p *platform) {
	js.Global().Set("shSealedRegion", js.ValueOf(map[string]any{
		"load": js.FuncOf(func(_ js.Value, args []js.Value) any {
			if len(args) < 2 {
				return "shSealedRegion.load(name, bytes): a file name and a Uint8Array required"
			}
			data, ok := regionBytes(args[1])
			if !ok {
				return sealedRefusal
			}
			msg := p.sealed.load(args[0].String(), data)
			clear(data)
			if msg == "" {
				p.restart()
			}
			return msg
		}),
		"erase": js.FuncOf(func(js.Value, []js.Value) any {
			p.sealed.erase()
			p.restart()
			return nil
		}),
		"status": js.FuncOf(func(js.Value, []js.Value) any {
			return p.sealed.status()
		}),
	}))
	js.Global().Set("shSyswRegion", js.ValueOf(map[string]any{
		"status": js.FuncOf(func(js.Value, []js.Value) any {
			return p.sysw.status()
		}),
	}))
	js.Global().Set("shRestart", js.FuncOf(func(js.Value, []js.Value) any {
		p.restart()
		return nil
	}))
}

// regionBytes copies at most one byte more than a region (both are 64 KiB), so
// a file that is too long is still seen to be too long.
func regionBytes(v js.Value) ([]byte, bool) {
	if !v.InstanceOf(js.Global().Get("Uint8Array")) {
		return nil, false
	}
	data := make([]byte, min(v.Get("length").Int(), seal.RegionLen+1))
	js.CopyBytesToGo(data, v)
	return data, true
}

// restart asks main's loop to end the session and boot again.
func (p *platform) restart() {
	p.restarting = true
	p.Wakeup()
}

// boot reports whether a restart was asked for, and drops the input meant for
// the session that ended.
func (p *platform) boot() bool {
	if !p.restarting {
		return false
	}
	p.restarting = false
	// The drawn plate spells what was cut; a restarted device shows none of it.
	p.plan.clear()
	p.toolpath.Reset()
	p.engraved.reset()
	for {
		select {
		case <-p.events:
		default:
			return true
		}
	}
}
