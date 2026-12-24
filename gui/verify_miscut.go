package gui

import "strings"

// A verify in which the holder accepted a correction of the ms1 he typed from
// the plate is not a pass (12-24 hunt, F2): the plate has wrong letters. The
// result names the plate and the number, and asks for a new one.

// ms1Miscut is one ms1 plate that was typed with corrected letters. slots are
// the policy slots its seed fills; a single-sig set has none.
type ms1Miscut struct {
	slots   []int
	letters int
}

const verifyMiscutTitle = "Cut Plate Again"

func verifyMiscutBody(plates []ms1Miscut) string {
	var b strings.Builder
	for _, p := range plates {
		b.WriteString("The plate 'ms1 secret share'")
		if len(p.slots) > 0 {
			b.WriteString(" of slot " + formatSlotList(p.slots))
		}
		b.WriteString(" has " + plateWord(p.letters, "wrong letter", "wrong letters") + ". ")
	}
	b.WriteString("The backup still reads, because this device corrected what you typed, but more damage can make it " +
		"unreadable. Cut it again. If you only mistyped, verify again.")
	return b.String()
}
