package gui

import (
	"fmt"
	"slices"
	"strconv"
	"time"

	"seedhammer.com/md"
)

// Lock entry (SPEC §6b, C11, C24, C25): kind, then unit, then digits, then an
// echo the operator can check.
//
// THE OPERATOR NEVER TYPES A RAW OPERAND. They type a count of blocks, a
// count of days, a block height, or eight date digits; the encoding is
// computed here. A raw `older(4210836)` on a screen is a number no one can
// check, and §4c's four bands overlap in the operand space -- 26280 is
// equally `older(26280)` and `after(26280)` -- so the KIND has to come from
// the operator's choice rather than from the number.
//
// THE DEVICE ENFORCES §4c ITSELF (§4c, §9 item 3, §12 item 7). md today
// accepts `older(0x400000)` -- zero time units, which BIP-68 line 46 defines
// as no lock at all (filed md-older-zero-time-units-not-refused) -- so every
// value produced here goes through md.Lock.Check before it is stored, and the
// entry bounds are the same bands where the operator meets them.

// composerDaysToUnits is §6b's days-to-units conversion, rounding UP: a day
// that rounded down would encode a lock shorter than the operator asked for.
func composerDaysToUnits(days uint32) uint32 {
	return uint32((uint64(days)*86400 + 511) / 512)
}

// The date-entry band (§6b). The floor is NOT §4c's operand floor: any date
// whose 00:00 UTC value is below 500,000,000 encodes as a block HEIGHT rather
// than a time (1985-11-05 00:00 UTC is 499,996,800), so the entry stops at
// 2009-01-03 and says so with §8t. The ceiling is the Unix-time ceiling
// §4c's time row stops at.
const (
	composerDateFloorUnix   uint32 = 1230940800 // 2009-01-03 00:00:00 UTC
	composerDateCeilingUnix uint32 = 2147472000 // 2038-01-19 00:00:00 UTC
)

// composerParseDateDigits splits a YYYYMMDD field. The pad types no
// separators (§6b), so the field is fixed-width and its shape is checked here
// rather than by a parser that would accept "2027-3-1".
func composerParseDateDigits(s string) (y, m, d int, ok bool) {
	if len(s) != 8 {
		return 0, 0, 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, 0, 0, false
		}
	}
	y, _ = strconv.Atoi(s[0:4])
	m, _ = strconv.Atoi(s[4:6])
	d, _ = strconv.Atoi(s[6:8])
	return y, m, d, true
}

// composerDateExists reports whether a calendar date is real.
//
// IT IS SEPARATE FROM THE BAND CHECK, and that separation is the fix for a
// live defect: composerDateToUnix returns (0, false) for EVERY failure --
// impossible date, below the floor, above the ceiling alike -- so a dispatch
// that tried to tell them apart by reading its uint32 result (`y > 2038 ||
// u == 0`) was a tautology, true on every failure, and "that date does not
// exist" was dead code. 2027-02-31 got the CEILING message, advising a block
// height for a date that will never exist at any height (F-458).
//
// The round trip is the test rather than a month-length table, for the reason
// composerDateToUnix states: time.Date NORMALISES, so 2027-02-31 becomes
// 2027-03-03 and would otherwise be silently accepted as a different date.
func composerDateExists(y, m, d int) bool {
	if m < 1 || m > 12 || d < 1 || d > 31 {
		return false
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	return t.Year() == y && int(t.Month()) == m && t.Day() == d
}

// composerDateToUnixUnbanded is composerDateToUnix without the band check:
// the raw Unix second a real calendar date denotes, so a caller can ask WHICH
// SIDE of the band it fell off. composerDateToUnix collapses every failure to
// (0, false), which is what made "before the floor" and "past the ceiling"
// indistinguishable to the refusal above.
//
// It assumes composerDateExists(y, m, d) has already passed -- time.Date
// NORMALISES, so 2027-02-31 would come back as a real second in March.
func composerDateToUnixUnbanded(y, m, d int) (int64, bool) {
	if !composerDateExists(y, m, d) {
		return 0, false
	}
	return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC).Unix(), true
}

// composerDateToUnix converts a calendar date to its 00:00:00 UTC Unix time
// and reports whether it is inside the entry band.
//
// IMPOSSIBLE DATES ARE CAUGHT BY THE ROUND TRIP, not by a month-length table.
// time.Date NORMALISES: 2027-02-31 becomes 2027-03-03 and would otherwise be
// silently accepted as a different date than the one typed. Comparing the
// components back is exact and needs no leap-year rule of its own.
func composerDateToUnix(y, m, d int) (uint32, bool) {
	if !composerDateExists(y, m, d) {
		return 0, false
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	u := t.Unix()
	if u < int64(composerDateFloorUnix) || u > int64(composerDateCeilingUnix) {
		return 0, false
	}
	return uint32(u), true
}

// composerLockBoundLine is §6b's bound line: the pack date or height when the
// relevant now: field is present, the bare disclaimer when it is not, and
// NOTHING for a relative lock, which nothing about the present bounds.
//
// The copy never says "now" and never withdraws the disclaimer, because a
// stale now: record can only weaken the below-bound refusal, never invent
// one.
func composerLockBoundLine(b composerBound, kind md.LockKind) string {
	switch kind {
	case md.LockOlderBlocks, md.LockOlderUnits:
		return ""
	case md.LockAfterTime:
		if b.hasBound {
			return composerCopyPackedDateBound(b.packDate())
		}
	case md.LockAfterHeight:
		if b.hasHeight {
			return composerCopyPackedHeightBound(b.height)
		}
	}
	return composerCopyNoBound()
}

// composerLockEcho is what the operator reads back: §8c's echo for the kind,
// then the bound line.
func composerLockEcho(l md.Lock, b composerBound) []string {
	var head string
	switch l.Kind {
	case md.LockOlderBlocks:
		head = composerCopyLockEchoBlocks(l.Value)
	case md.LockOlderUnits:
		head = composerCopyLockEchoDays(composerUnitsToDays(l.Value), l.Value)
	case md.LockAfterHeight:
		head = composerCopyLockEchoHeight(l.Value)
	case md.LockAfterTime:
		t := time.Unix(int64(l.Value), 0).UTC()
		head = composerCopyLockEchoDate(t.Year(), int(t.Month()), t.Day())
	}
	out := []string{head}
	if line := composerLockBoundLine(b, l.Kind); line != "" {
		out = append(out, line)
	}
	return out
}

// composerLockBelowBound returns the §8o body when the lock is below the
// payload's bound, or "" when it is not. A field that is ABSENT bounds
// nothing (§6b), which is why each arm checks its own presence flag.
func composerLockBelowBound(l md.Lock, b composerBound) string {
	switch l.Kind {
	case md.LockAfterTime:
		if b.hasBound && l.Value < b.seconds {
			return composerCopyBelowBoundDate()
		}
	case md.LockAfterHeight:
		if b.hasHeight && l.Value < b.height {
			return composerCopyBelowBoundHeight()
		}
	}
	return ""
}

// composerLockAccept is the ONE gate every entered lock passes: §4c through
// md.Lock.Check, then the payload bound. Both refusals name what to do
// instead and print no encoding (§11).
func composerLockAccept(ctx *Context, th *Colors, l md.Lock, b composerBound) bool {
	if err := l.Check(); err != nil {
		// Reached only by a bound this file and md disagree about, which is a
		// defect rather than an operator error -- so it says so instead of
		// showing a §8 line that would misdescribe it.
		showError(ctx, th, "Time lock", "This device will not write that lock value.")
		return false
	}
	if body := composerLockBelowBound(l, b); body != "" {
		showError(ctx, th, "Time lock", body)
		return false
	}
	return true
}

// composerLockEdit is §6b's kind, unit, digits, echo.
func composerLockEdit(ctx *Context, th *Colors, st *composerState, idx int) bool {
	title := composerLockTitle(idx)
	kindCS := &ChoiceScreen{
		Title:   title,
		Lead:    "What kind of time lock?",
		Choices: []string{"None", "After a wait", "After a date or height"},
	}
	// A path that opens at a height, typed or still to be typed, opens this
	// menu on that height: on "None", pressing straight through would take the
	// lock off.
	before := st.list.Paths[idx].Lock
	atHeight := before != nil && before.Kind == md.LockAfterHeight
	if atHeight {
		kindCS.Initial = 2
	}
	kindSel, ok := kindCS.Choose(ctx, th)
	if !ok {
		return false
	}
	if kindSel == 0 {
		st.list.Paths[idx].Lock = nil
		return true
	}

	var lock md.Lock
	if kindSel == 1 {
		unitCS := &ChoiceScreen{Title: title, Lead: "Measured how?", Choices: []string{"Blocks", "Days"}}
		unitSel, ok := unitCS.Choose(ctx, th)
		if !ok {
			return false
		}
		if unitSel == 0 {
			frag, ok := composerDigitEntry(ctx, th, title, "How many blocks?", 5, func(s string) (string, bool) {
				// AN EMPTY FIELD IS NOT A CEILING BREACH. Returning §8u for
				// every unparseable fragment meant the operator read
				// "Relative locks reach at most 455 days..." before typing a
				// digit -- a refusal for a limit they had not approached. The
				// date and height pads already say what to type first.
				return composerBlocksBandEcho(s)
			})
			if !ok {
				return false
			}
			n, _ := strconv.ParseUint(frag, 10, 32)
			lock = md.Lock{Kind: md.LockOlderBlocks, Value: uint32(n)}
		} else {
			frag, ok := composerDigitEntry(ctx, th, title, "How many days?", 3, func(s string) (string, bool) {
				return composerDaysBandEcho(s)
			})
			if !ok {
				return false
			}
			n, _ := strconv.ParseUint(frag, 10, 32)
			lock = md.Lock{Kind: md.LockOlderUnits, Value: composerDaysToUnits(uint32(n))}
		}
	} else {
		absCS := &ChoiceScreen{Title: title, Lead: "Named how?", Choices: []string{"A date", "A block height"}}
		if atHeight {
			absCS.Initial = 1
		}
		absSel, ok := absCS.Choose(ctx, th)
		if !ok {
			return false
		}
		// SAID BEFORE THE PAD, not under its digits: no digits would be right.
		kind := md.LockAfterTime
		if absSel == 1 {
			kind = md.LockAfterHeight
		}
		if body := composerNotCounted(st, idx, &md.Lock{Kind: kind}); body != "" {
			showError(ctx, th, "Time lock", body)
			return false
		}
		if absSel == 0 {
			frag, ok := composerDigitEntry(ctx, th, title, "Date as YYYYMMDD", 8, func(s string) (string, bool) {
				line, ok := composerDateBandEcho(s)
				return composerBoundEcho(st.bound, composerDateLock(s), line, ok)
			})
			if !ok {
				return false
			}
			lock = composerDateLock(frag)
		} else {
			frag, ok := composerDigitEntry(ctx, th, title, "Block height", 9, func(s string) (string, bool) {
				line, ok := composerHeightBandEcho(s)
				l := composerHeightLock(s)
				switch earliest, bounded := composerEarliestHeight(st, idx); {
				case bounded && earliest > composerHeightCeiling:
					return composerCopyNoHeightLateEnough(), false
				case ok && bounded && uint64(l.Value) < earliest:
					return composerCopyHeightTooEarly(earliest), false
				}
				return composerBoundEcho(st.bound, l, line, ok)
			})
			if !ok {
				return false
			}
			lock = composerHeightLock(frag)
		}
	}

	if !composerLockAccept(ctx, th, lock, st.bound) {
		return false
	}
	// THE ECHO IS A CONFIRM, not a notice: §6b's "kind, unit, digits, echo"
	// ends with the operator reading it back, and Back here discards the lock
	// rather than storing an operand nobody agreed to.
	if !composerLockConfirm(ctx, th, st, idx, lock) {
		return false
	}
	st.list.Paths[idx].Lock = &lock
	return true
}

func composerLockTitle(idx int) string { return fmt.Sprintf("Path %d lock", idx+1) }

// composerLockConfirm reads lock back for path idx and is false on Back. The
// height that a template asks for has what the path does next to it.
func composerLockConfirm(ctx *Context, th *Colors, st *composerState, idx int, lock md.Lock) bool {
	echo := composerLockEcho(lock, st.bound)
	template := composerAsksHeightOf(st, idx) && lock.Kind == md.LockAfterHeight
	if template {
		echo = slices.Insert(echo, 1, composerCopyHeightOneKey(st.list.Paths[idx].Keys))
	}
	if !composerReadScreen(ctx, th, composerLockTitle(idx), echo) {
		return false
	}
	if template {
		// Kept for Done, which asks again once other keys spend on the path.
		if st.heightsConfirmed == nil {
			st.heightsConfirmed = make(map[string]struct{})
		}
		st.heightsConfirmed[composerHeightConfirmation(st, idx, lock)] = struct{}{}
	}
	return true
}

// composerLastPathStep asks at Done what only the person can answer for a
// template's last path: a height that was confirmed for other keys than the path
// has now, and a path that can open before another one. It is false when the
// person goes back to the paths.
func composerLastPathStep(ctx *Context, th *Colors, st *composerState) bool {
	if !st.asksHeight {
		return true
	}
	last := composerLastPath(st)
	if last < 0 {
		return true
	}
	if l := st.list.Paths[last].Lock; l != nil && l.Kind == md.LockAfterHeight {
		if _, ok := st.heightsConfirmed[composerHeightConfirmation(st, last, *l)]; !ok &&
			!composerLockConfirm(ctx, th, st, last, *l) {
			return false
		}
	}
	question := composerLastPathQuestion(st)
	if question == "" {
		return true
	}
	sel, ok := composerPickScreen(ctx, th, composerLockTitle(last), question, composerLastPathRows)
	return ok && sel == 1
}

// composerLastPathRows opens on the way back, so a second press of the button
// that chose Done does not answer yes.
var composerLastPathRows = []string{"Go back", "Yes, keep it"}

// composerDateLock and composerHeightLock are the locks a fragment of the two
// absolute pads means, once its band has accepted it.
func composerDateLock(frag string) md.Lock {
	y, m, d, _ := composerParseDateDigits(frag)
	u, _ := composerDateToUnix(y, m, d)
	return md.Lock{Kind: md.LockAfterTime, Value: u}
}

func composerHeightLock(frag string) md.Lock {
	n, _ := strconv.ParseUint(frag, 10, 64)
	return md.Lock{Kind: md.LockAfterHeight, Value: uint32(n)}
}

// composerBoundEcho adds the payload's bound to an absolute pad's answer
// (line, ok), so a date or height before the payload was packed is refused
// under the digits, as every other limit of the pad is (F-525). It was a modal
// in composerLockAccept, and leaving that modal lost the digits and the lock.
// composerLockAccept still asks: it is the gate, this is where it is said.
func composerBoundEcho(b composerBound, l md.Lock, line string, ok bool) (string, bool) {
	if !ok {
		return line, false
	}
	if body := composerLockBelowBound(l, b); body != "" {
		return body, false
	}
	return line, true
}

// The three RELATIVE/ABSOLUTE entry bands, named rather than written inline in
// composerLockEdit's closures (review r0 M-1).
//
// They bound what the operator can TYPE. md.Lock.Check is the emitter's gate
// and catches an out-of-band value either way (§12 item 7), so a drift here
// costs no wrong plate -- it costs the COPY: composerLockAccept would draw
// "This device will not write that lock value.", the builder-defect line,
// instead of §8u or the band hint, at an operator who typed one too many. As
// closures they had no caller a test could reach, so widening any of them by
// one left the whole suite green.
//
// AN EMPTY FIELD SAYS WHAT TO TYPE, not what is too much (§8u, journey M-2):
// echoing the ceiling at someone who has typed nothing answers a question they
// have not asked.

func composerBlocksBandEcho(s string) (string, bool) {
	if s == "" {
		return "1 to 65535 blocks", false
	}
	n, err := strconv.ParseUint(s, 10, 32)
	if err == nil && n == 0 {
		return "1 to 65535 blocks", false
	}
	if err != nil || n < 1 || n > 65535 {
		return composerCopyRelativeCeiling(), false
	}
	return composerCopyLockEchoBlocks(uint32(n)), true
}

func composerDaysBandEcho(s string) (string, bool) {
	if s == "" {
		return "1 to 388 days", false
	}
	n, err := strconv.ParseUint(s, 10, 32)
	if err == nil && n == 0 {
		return "1 to 388 days", false
	}
	if err != nil || n < 1 || n > 388 {
		return composerCopyRelativeCeiling(), false
	}
	return composerCopyLockEchoDays(uint32(n), composerDaysToUnits(uint32(n))), true
}

// composerDateBandEcho is the DATE pad's band, named alongside the three above
// for the reason their shared header gives: as a closure it had no caller a test
// could reach, so widening it left the suite green. W-4's geometry gate renders
// all four pads and needs the real validators, not copies of them -- a copy in a
// test is a second answer to a question that must have one.
func composerDateBandEcho(s string) (string, bool) {
	y, m, d, parsed := composerParseDateDigits(s)
	if !parsed {
		return "eight digits, YYYYMMDD", false
	}
	_, inBand := composerDateToUnix(y, m, d)
	if !inBand {
		// THE THREE FAILURES ARE TOLD APART BY WHAT THEY ARE, not by reading
		// the returned operand. `u` is 0 on every failure path, so
		// `y > 2038 || u == 0` was a tautology and "that date does not exist"
		// was dead code -- 2027-02-31 got the CEILING message, advising a block
		// height for a date that no height makes real (F-458).
		if !composerDateExists(y, m, d) {
			return "that date does not exist", false
		}
		// THE FLOOR IS A UNIX TIME, NOT A YEAR (fable review r0 M-4 = lens 1
		// M-1). The floor is 2009-01-03, so `y < 2009` left 2009-01-01 and
		// 2009-01-02 -- two real calendar days below the floor -- falling
		// through to the CEILING arm, which advised a block height for a date
		// that is too EARLY. The refusal refused either way (no operand
		// reaches the artifact, and md.Lock.Check refuses too), so this is a
		// wrong-reason refusal rather than a wrong wallet; the comparison is
		// against the same constant composerDateToUnix banded on, so the two
		// cannot disagree again.
		if u, _ := composerDateToUnixUnbanded(y, m, d); u < int64(composerDateFloorUnix) {
			return composerCopyDateFloor(), false
		}
		// A DATE PAST THE CEILING EXISTS; the build will not write it as a TIME
		// lock. §4d's first archetype, simple-timelocked-inheritance, is exactly
		// where a twenty-year date is the ordinary case, so the operator is told
		// the limit and the alternative rather than being left to retype.
		return composerCopyDateCeiling(), false
	}
	// THE RAW OPERAND IS NOT SHOWN. §6b's premise is that the operator never
	// types one, and the echo screen after this prints §8c's clean form, so the
	// number added nothing anyone could check.
	return composerCopyLockEchoDate(y, m, d), true
}

// composerHeightCeiling is the last block height a lock can name (§4c).
const composerHeightCeiling = 499_999_999

func composerHeightBandEcho(s string) (string, bool) {
	n, err := strconv.ParseUint(s, 10, 64)
	if err != nil || n < 1 || n > composerHeightCeiling {
		return "1 to 499999999", false
	}
	return composerCopyLockEchoHeight(uint32(n)), true
}
