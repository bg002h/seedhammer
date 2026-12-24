// This file deliberately carries NO build tag, for the reason toolpath.go
// gives: the js half (region_js.go) cannot be tested on this host.

package main

import (
	"bytes"

	"seedhammer.com/seal"
	"seedhammer.com/sysw"
)

// The two flash regions the page can write, in picotool's place: the Sealed
// Payload's and the systemwide one. gui reads both at boot, as the machine
// does, so a change shows after a restart (window.shRestart).

const (
	sealedRefusal = "This file is not a 65536-byte sealed region image; the sealed region is unchanged."
	syswRefusal   = "This file is not a systemwide payload written by me sysw pack; the systemwide region is unchanged."
)

// sealedRegion starts with the built-in test payload; the page can load a
// region image into it or erase it.
type sealedRegion struct {
	builtin seal.Reader
	// state is what the status line says after "Sealed region: ".
	state string
	// data is the loaded image, nil when the region is built-in or blank.
	data  []byte
	blank bool
}

func newSealedRegion(builtin seal.Reader) *sealedRegion {
	return &sealedRegion{builtin: builtin, state: "built-in test payload"}
}

// load takes a whole region image, as mr-sitting's practice writes it, and
// returns "" or the sentence the page shows. A refused file changes nothing.
func (r *sealedRegion) load(name string, image []byte) string {
	if len(image) != seal.RegionLen || !bytes.HasPrefix(image, []byte(seal.Magic)) {
		return sealedRefusal
	}
	clear(r.data)
	r.data, r.blank = bytes.Clone(image), false
	r.state = "loaded " + name
	return ""
}

// erase leaves the region blank and zeroes a loaded image: a practice's
// payload may hold a seed the holder typed.
func (r *sealedRegion) erase() {
	clear(r.data)
	r.data, r.blank = nil, true
	r.state = "blank"
}

func (r *sealedRegion) reader() seal.Reader {
	if r.data == nil && !r.blank {
		return r.builtin
	}
	return seal.BytesReader{Data: r.data}
}

func (r *sealedRegion) status() string { return "Sealed region: " + r.state }

// syswRegion serves one of the built-in containers, the operator's own, or
// nothing.
type syswRegion struct {
	builtins map[string]sysw.Reader
	current  sysw.Reader
	state    string
	// data is the operator's container, nil otherwise.
	data []byte
}

func newSyswRegion(builtins map[string]sysw.Reader) *syswRegion {
	r := &syswRegion{builtins: builtins}
	// The records payload is what every journey and screenshot was captured
	// against; a walk opts in to another.
	r.choose("records")
	return r
}

// choose serves a built-in container by name, or with "none" an empty region.
// It reports false, and changes nothing, for any other name.
func (r *syswRegion) choose(which string) bool {
	b, ok := r.builtins[which]
	if !ok && which != "none" {
		return false
	}
	clear(r.data)
	r.data = nil
	// For "none" b is nil, which is a SUPPORTED reader: a machine with an
	// empty region.
	r.current = b
	r.state = "blank"
	if ok {
		r.state = "built-in test payload (" + which + ")"
	}
	return true
}

// load takes the container `me sysw pack` writes, bare or padded to the region
// (--region), and returns "" or the sentence the page shows. Only the magic and
// the size are judged here: what a damaged container looks like is the
// firmware's to say.
func (r *syswRegion) load(name string, file []byte) string {
	if len(file) > sysw.RegionLen || !bytes.HasPrefix(file, sysw.MAGIC[:]) {
		return syswRefusal
	}
	clear(r.data)
	r.data = bytes.Clone(file)
	r.current = sysw.BytesReader{Data: r.data}
	r.state = "loaded " + name
	return ""
}

func (r *syswRegion) reader() sysw.Reader { return r.current }

func (r *syswRegion) status() string { return "Systemwide region: " + r.state }
