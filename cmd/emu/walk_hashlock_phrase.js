// H2 acceptance walk (IMPLEMENTATION_PLAN_hashlock_H2_device.md Task 5 Step 1):
// a hashlock phrase typed on the machine derives the digest ms hashlock derives
// on the host.
//
//   const w = await import("./walk_hashlock_phrase.js");
//   await w.run();
//
// NOT loaded by index.html: this drives the machine. It composes a policy and
// assigns a hash on the last trial, and a page that starts driving because
// somebody opened it is a trap.
//
// THE ORACLE IS THE CORPUS, NEVER THIS FILE'S ARITHMETIC. Every expected value
// below is a CONSTANT copied from ms-codec 0.8.0's own vectors, vendored at
// hashlock/testdata/hashlock-v0.8.json and pinned by
// hashlock/testdata/hashlock-v0.8.provenance.json (sha256
// a46c197a...11d30, mnemonic-secret cd0a60f). Nothing here recomputes a
// digest -- a walk that derived its own expectation would agree with a wrong
// device. The corpus is not fetchable from this page (it is outside the served
// cmd/emu directory), so each row names the corpus field it was copied from.
//
// Four trials, all through ONE `Which hash?` screen: Back at the phrase screen
// drops the phrase and returns there (spec §4.6), so the next trial starts
// clean without leaving the composer.
//
//   1. typed     "correct horse battery staple", SHA-256  -> derivation[0].sha256_h
//   2. control   "correct horse battery stapl"  (one char short), SHA-256
//                -> must NOT show trial 1's digest. This is what makes the
//                   walk falsifiable: without it, a screen that ignored the
//                   typed bytes entirely would still "pass" three times.
//   3. mixed     "Correct Horse Battery Staple", SHA-256  -> the mixed-case
//                   row's sha256_h. A screen that lowercased, trimmed or
//                   otherwise normalised the phrase (spec §2 forbids all of
//                   it) shows trial 1's digest here instead.
//   4. hardened  "correct horse battery staple", Hardened -> derivation[0]
//                   .hardened_h, after the countdown; then HOLD, so the digest
//                   is actually assigned and the reconciliation screen (§4.5)
//                   is reached.
//
// THEN THE H6 ARM (IMPLEMENTATION_PLAN_hashlock_H6_preimage_plates.md Task 12,
// spec §11.7): a SECOND, KEYED path is added and left unseated, the composition
// is driven to Done, one preimage plate is ACCEPTED at §5.3's pick screen, and
// §8.3's census row is asserted to carry THE SAME first8..last8 the confirm
// modal carried. The token is parsed out of each frame, so the comparison is
// one screen against another rather than a constant against itself.
//
// THE SECOND PATH IS NORMATIVE, NOT CONVENIENCE. md.Compose refuses a wholly
// key-less composition ("every path is key-less; at least one path must hold a
// key"), so the one-path composition trials 1-4 build cannot reach Done at all:
// it stops at a refusal, not at a census. Leaving that path UNSEATED is §12
// item 3's own shape and is what collapses the form choice to a single notice.
//
// AND THE CENSUS PAGES. §11.7 measured it at 11 lines over 3 pages -- §8.3's
// heading and rows begin on page 2, the apart-storage line is on page 3 -- and
// composerReadScreen withholds the continue affordance until the last page has
// been laid out once. readPages() below reads all of them.
//
// WHAT THE SCREEN SAYS IS NOT WHAT THE POLICY HOLDS (H5 §4, F-485). Trials 1-4
// above assert DISPLAYED tokens, and until this revision that was the whole
// walk -- so two defects passed it: a hash assigned BEFORE the hold-to-confirm
// (Back after reading the digest would have left it set), and a stored digest
// that differs from the displayed one. Both are red in CI's gui tests; neither
// was visible to the gate the stage closes on.
//
// So trial 4 also reads window.shComposerPathHashes(), the composition-state
// seam (gui/composer_state_hook.go, cmd/emu/composer_js.go):
//
//   * with the confirm modal UP and before the hold, the edited path's hash is
//     `null` -- the assignment has not happened yet. The read is pinned to that
//     frame rather than taken "some time before the hold", because a read taken
//     earlier passes trivially and proves nothing about the ORDER.
//   * after the hold, it is the corpus's FULL hardened digest at the kind's own
//     width (64 hex for sha256, 40 for a 20-byte kind), and its
//     first8..last8 is the token the confirm modal displayed. Full hex on both
//     sides: comparing one abbreviation against another would accept 2^192
//     wrong digests.
//   * the reconciliation screen carries that same token AND the same
//     `chars: <n>` the confirm modal carried (§1.5).
//
// IT ONLY EVER READS. Driving stays with shTap/shPress/shRelease, which inject
// the events a finger would; a walk that reached past a screen would prove less
// than the operator's own hands do.
//
// ROW PICKING STAYS BY INDEX, and F-485's note about it is answered rather than
// deferred. chooseRow(i, expect, label) taps the i-th rectangle shTargets
// reports and then ASSERTS WHERE IT LANDED, so a moved row fails at the landing
// assertion with the screen it reached. A label pick is not available: shTargets
// returns bare rectangles because frameTargets drops the tag on purpose
// (cmd/emu/screen.go), so picking by label would need a second gui seam for no
// safety the landing assertion does not already give.
//
// Helpers are inlined from walk_h0_preimage.js / shots_composer.js (they are
// not exported there).
//
// THE KEYBOARD GRID WAS PROBED, NOT DERIVED -- during H2, on the emulator build
// of e1bf137, and NOT re-probed for H5. Nothing in this stage moves it: H5 §3
// narrows the lead's band and the lead stays two lines (44 px) at both widths,
// so kbd.MaxHeight is 209 before and after (gui/composer_hashlock_geometry_test
// .go logs it on every run) and the grid the centres below belong to is the
// same one. Run (a) of the three-run acceptance re-proves it end to end anyway:
// a moved key mistypes the phrase and trial 1 misses its digest.
// window.shTargets() is no help here: it hit-tests only the CENTRE COLUMN, and
// on the 10-key `qwertyuiop` row x=240 lands in the 8 px gap BETWEEN two keys,
// so that row is missing from its output entirely. The phrase screen has no
// usable readout either -- hashlockPhraseFlow gives the keyboard a MaxHeight
// that leaves no room for one, so PassphraseKeyboard.Layout clamps it away and
// there is no reveal key (a seed
// keyboard, design/FIX_seed_visible.md).
//
// So the grid was measured by TAPPING: x swept in 4 px steps across each row
// with the n/100 counter as the oracle (a tap that increments it hit a key; one
// that does not fell in a gap). The bands come out as
//
//   y=152  qwertyuiop  centres  86 120 154 188 222 256 290 324 358 392
//   y=198  asdfghjkl   centres 103 137 171 205 239 273 307 341 375
//   y=244  zxcvbnm     centres 137 171 205 239 273 307 341
//
// -- a uniform 34 px pitch (26 px of it live, 8 px dead) with every row centred
// on x=239, i.e. key j of an n-key row at 239 - 17(n-1) + 34j. The page-cycle
// and space keys were re-measured for the seed keyboard (FIX_seed_visible), tapping along
// y=290.
//
// None of that is what makes the mapping trustworthy: the DIGEST is. One
// mistyped character changes sha256 completely, so trial 1 landing on
// b867db87..edbc96cb is a 28-character proof that every press hit the key this
// file believes it did -- and trial 2 proves the assertion can fail.

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const squash = (s) => String(s).replace(/\s+/g, "");
const BACK = [453, 70];
const CONFIRM = [453, 249];
const CAROUSEL_NEXT = [455, 160];

// ── the corpus constants (hashlock/testdata/hashlock-v0.8.json) ──────────────
const ANCHOR = "correct horse battery staple";        // derivation[0].phrase
const ANCHOR_SHA_H = "b867db87..edbc96cb";            // derivation[0].sha256_h, first8..last8
const ANCHOR_HARD_H = "3cf5d421..b70a4c12";           // derivation[0].hardened_h, first8..last8
// The same row's hardened_h WHOLE, for the stored-versus-displayed comparison.
// Copied from the corpus, never recomputed here.
const ANCHOR_HARD_FULL =
  "3cf5d421caf2a9c8eb9de1d400866ea7d475e6ba978861bb0167a37cb70a4c12";
// derivation[0].hardened_h_ripemd160 -- the SAME phrase and method at a
// different KIND, which is what SPEC_hashlock_kinds §12 item 2 asks the walk to
// assert. 40 hex, not 64: the width is the kind's.
const ANCHOR_HARD_RIPEMD160 = "09e7bb5051d89788fb4e4b374126721dbcc2946b";
const KIND_ROW_RIPEMD160 = 2;   // composerHashKinds order: sha256, hash256, ripemd160, hash160
const MIXED = "Correct Horse Battery Staple";         // the mixed-case derivation row's phrase
const MIXED_SHA_H = "95d44470..2297a7ff";             // that row's sha256_h, first8..last8
const CONTROL = "correct horse battery stapl";        // NOT a corpus row: one character short

// ── the keyboard ────────────────────────────────────────────────────────────
const PP_PAGES = [
  ["qwertyuiop", "asdfghjkl", "zxcvbnm"],
  ["QWERTYUIOP", "ASDFGHJKL", "ZXCVBNM"],
];
const PP_ROW_Y = [152, 198, 244];
const PP_FN_Y = 290;
const PP_PAGE_CYCLE = [180, PP_FN_Y];   // seed keyboard: page-cycle x=153..209 on every page
const PP_SPACE = [255, PP_FN_Y];        // page 0's space key, x=216..294 on the seed keyboard
const PP_PITCH = 34;
const PP_NPAGES = 4;                    // lower, upper, symbols, symbols2

/** Where key j of an n-key row sits: rows are centred on x=239 at a 34px pitch. */
const ppKeyX = (n, j) => 239 - 17 * (n - 1) + PP_PITCH * j;

/** [page, x, y] for a character this walk types, or null if it is not on a letter page. */
function ppKeyPoint(ch) {
  for (let p = 0; p < PP_PAGES.length; p++) {
    for (let r = 0; r < PP_PAGES[p].length; r++) {
      const j = PP_PAGES[p][r].indexOf(ch);
      if (j >= 0) return [p, ppKeyX(PP_PAGES[p][r].length, j), PP_ROW_Y[r]];
    }
  }
  if (ch === " ") return [0, PP_SPACE[0], PP_SPACE[1]];
  throw new Error(`no key for ${JSON.stringify(ch)} on the pages this walk drives`);
}

const tap = async ([x, y], settle = 250) => { window.shTap(x, y); await sleep(settle); };

async function waitFor(needle, timeoutMs = 20000) {
  const want = squash(needle);
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    const text = window.shScreen();
    if (squash(text).includes(want)) return text;
    if (Date.now() >= deadline) {
      throw new Error(`waitFor(${JSON.stringify(needle)}) timed out after ${timeoutMs}ms; screen reads ${JSON.stringify(text)}`);
    }
    await sleep(50);
  }
}

function must(text, needle, why) {
  if (!squash(text).includes(squash(needle))) {
    throw new Error(`${why}: the screen does not carry ${JSON.stringify(needle)}.\nScreen: ${JSON.stringify(text)}`);
  }
}

/** The first of `needles` to appear -- for a screen that may be gone before it is polled. */
async function raceFor(needles, timeoutMs = 20000) {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    const text = squash(window.shScreen());
    for (const n of needles) if (text.includes(squash(n))) return n;
    if (Date.now() >= deadline) {
      throw new Error(`none of ${JSON.stringify(needles)} appeared within ${timeoutMs}ms; screen reads ${JSON.stringify(window.shScreen())}`);
    }
    await sleep(50);
  }
}

function mustNot(text, needle, why) {
  if (squash(text).includes(squash(needle))) {
    throw new Error(`${why}: the screen carries ${JSON.stringify(needle)} and must not.\nScreen: ${JSON.stringify(text)}`);
  }
}

async function goTo(program, max = 14) {
  const want = squash(program);
  for (let i = 0; i < max; i++) {
    if (squash(window.shScreen()).startsWith(want)) return i;
    await tap(CAROUSEL_NEXT, 200);
  }
  throw new Error(`goTo(${program}) never arrived; screen reads ${JSON.stringify(window.shScreen())}`);
}

/**
 * Select row `i` of the frame on screen NOW and take it.
 *
 * The coordinates are READ from window.shTargets(), not derived: it reports the
 * hit regions op.Drawer recorded, so this taps where a finger would land and
 * cannot tap a row that is not drawn. `expect` is not politeness -- a tap on
 * the wrong row picks a different parameter and the flow carries on happily.
 */
async function chooseRow(i, expect, label, settle = 350) {
  if (typeof window.shTargets !== "function") {
    throw new Error("shTargets is missing -- STALE emu.wasm. The browser caches it and a " +
      "cache-buster on index.html does not help; serve on a FRESH port.");
  }
  const targets = window.shTargets();
  if (i >= targets.length) {
    throw new Error(`choosing ${label}: the frame offers ${targets.length} tappable row(s), so row ${i} ` +
      `cannot be reached BY TOUCH.\nScreen: ${JSON.stringify(window.shScreen())}`);
  }
  await tap([targets[i].cx, targets[i].cy], 300);
  await tap(CONFIRM, settle);
  if (expect === null) return;
  try {
    await waitFor(expect);
  } catch (e) {
    throw new Error(`choosing ${label} (row ${i} of ${targets.length}) did not land on ${JSON.stringify(expect)}: ${e.message}`);
  }
}

/**
 * The hold-to-confirm gesture, with an explicit RELEASE.
 *
 * The release is load-bearing, for the same reason the gui harness's own
 * holdConfirm documents: the event router tracks ONE pointer contact, so a
 * second hold with no release in between routes to the FIRST screen's defunct
 * clickable and never leaves 0%. This walk holds three screens in sequence.
 */
async function hold([x, y], ms = 1800) {
  window.shPress(x, y);
  await sleep(ms);
  window.shRelease(x, y);
  await sleep(400);
}

/** Type `s` on the passphrase keyboard, cycling pages by touch as needed. */
async function typePhrase(s) {
  let page = 0;
  for (const ch of s) {
    const [want, x, y] = ppKeyPoint(ch);
    for (let n = 0; page !== want; n++) {
      if (n > PP_NPAGES) throw new Error(`the keyboard never reached page ${want}`);
      await tap(PP_PAGE_CYCLE, 120);
      page = (page + 1) % PP_NPAGES;
    }
    await tap([x, y], 80);
  }
  await waitFor(`${s.length}/100`);
}

/**
 * One trial, from `Which hash?` and back to it.
 *
 * method is "sha256" or "hardened". Returns {modal, firstFrame}: the confirm
 * modal's text, and which of the derivation screen / the modal appeared first.
 * The caller asserts on it; nothing here knows what a right answer looks like.
 *
 * firstFrame is a RACE and not an assertion, deliberately. The hardened
 * countdown is ~10 s of real PBKDF2 on the SH2 and effectively instant in
 * wasm, so on this emulator the confirm modal is usually already up by the
 * time the next poll runs. Demanding "Deriving" here would make the walk fail
 * on a device that is merely fast -- a timing assertion dressed as a
 * behavioural one. `TestHashlockDeriveKeepsAwakeUnderTheScreensaver` is what
 * gates that screen, in CI, on a clock the test controls.
 */
async function trial(phrase, method, kindRow = 0) {
  await waitFor("Type a hashlock phrase");
  await chooseRow(0, "32-byte value", "Type a hashlock phrase");   // the §8i rule modal
  await tap(CONFIRM, 500);
  await pickKind(kindRow);                                         // §7.1's kind screen
  await waitFor("Hashlock phrase");
  await typePhrase(phrase);
  await tap(CONFIRM, 500);                                          // OK
  await waitFor("Which method?");
  if (method === "sha256") {
    await chooseRow(1, "brainwallet", "SHA-256");                   // §4.3b, always warns
    await hold(CONFIRM);
  } else {
    await chooseRow(0, null, "Hardened (about 10 s)");              // 28 chars: no §4.3a modal
  }
  const firstFrame = await raceFor(["Deriving", "Write down the phrase"], 60000);
  const modal = await waitFor("Write down the phrase", 60000);     // the countdown is ~10 s on the SH2
  must(modal, "method: " + method, "the confirm modal's method line");
  must(modal, "chars: " + phrase.length, "the confirm modal's char count");
  return { modal, firstFrame };
}

/**
 * The composition's STORED path hashes, as {kind, digest} or null, in path
 * order.
 *
 * THE ENTRY CARRIES THE KIND (SPEC_hashlock_kinds §12 item 2), because a walk
 * that asserts only the digest cannot tell sha256 from hash256 -- both are 64
 * hex -- so the acceptance that a non-sha256 composition "stores that kind" was
 * not merely unrun through the old seam, it was unbuildable.
 *
 * THE DIGEST WIDTH IS THE KIND'S (§7.3): 64 hex for sha256 and hash256, 40 for
 * ripemd160 and hash160. Never assume 64 -- the seam used to hand out the
 * padded 32-byte array, which returned 64 for every kind and made the
 * stored-versus-displayed assertion unfalsifiable for the 20-byte ones.
 *
 * Throws rather than returning undefined when the seam is missing: an emulator
 * built before H5 has no shComposerPathHashes, and a walk that silently skipped
 * the stored-versus-displayed assertions would report the same PASS as one that
 * ran them.
 */
function pathHashes(where) {
  if (typeof window.shComposerPathHashes !== "function") {
    throw new Error("shComposerPathHashes is missing -- STALE emu.wasm. The browser caches it " +
      "and a cache-buster on index.html does not help; serve on a FRESH port.");
  }
  const h = window.shComposerPathHashes();
  if (h === null) {
    throw new Error(`${where}: no composition is running, so there is nothing stored to compare ` +
      `against. The walk is not where it thinks it is.\nScreen: ${JSON.stringify(window.shScreen())}`);
  }
  return h;
}

/**
 * first8..last8 of a hex digest -- the abbreviation gui.hashlockFirst8Last8 draws.
 *
 * Slices from the END, not at 56, so it is correct at both widths. The Go side
 * (gui/composer_hashlock.go hashlockFirst8Last8, gui/composer_consent.go
 * composerDigestShort) slices the same way for the same reason: h[56:] PANICS
 * on a 40-hex digest.
 */
const short8 = (hexDigest) => `${hexDigest.slice(0, 8)}..${hexDigest.slice(-8)}`;

/**
 * The first8..last8 token a frame DREW, read out of the frame itself.
 *
 * THIS IS WHAT MAKES THE STORED-VERSUS-DISPLAYED ASSERTION FALSIFIABLE. Comparing
 * short8(stored) against a constant this file also compares the stored value
 * against is a tautology: once the corpus check has passed, the abbreviation
 * check cannot fail under any device behaviour, so the assertion spec §4.5(c)
 * exists to exercise would have no failing input. Reading the token the screen
 * actually painted makes "the screen showed one digest and the policy holds
 * another" a claim about two independent sources.
 *
 * The confirm modal and the reconcile screen both open `hash  <first8>..<last8>`
 * (gui/composer_copy.go), and squash() removes the two spaces, so the first
 * match is the header token. Throws rather than returning null: a walk that
 * silently skipped this comparison would report the same PASS as one that ran it.
 */
function drawnToken(frame, where) {
  // `hash <kind> <first8>..<last8>` since SPEC_hashlock_kinds §13.2 put the
  // kind between the label and the digest. The kind group is optional so this
  // still reads a pre-cycle frame, and it is NOT captured -- callers compare
  // tokens, and returning "sha2563cf5..." here would make every comparison
  // fail in a way that looks like a digest mismatch.
  //
  // squash() strips the spaces, so the kind runs straight into the digest:
  // "hashsha2563cf5d421..b70a4c12". The token itself is unambiguous ([0-9a-f]
  // exactly 8, then "..", then 8), which is what lets the kind be skipped
  // without knowing its length -- `hash256` is hex-shaped and would otherwise
  // be a real hazard here.
  const m = squash(frame).match(/hash(?:sha256|hash256|ripemd160|hash160)?([0-9a-f]{8}\.\.[0-9a-f]{8})/);
  if (m === null) {
    throw new Error(`${where}: no \`hash [<kind>] <first8>..<last8>\` token in the frame, so ` +
      `there is nothing to compare the STORED digest against.\nScreen: ${JSON.stringify(frame)}`);
  }
  return m[1];
}

// ─── the H6 arm's helpers (§11.7) ────────────────────────────────────────────
const PAGE_BTN = [453, 160];            // Button2: the pager on every paged screen

/**
 * Every page of a paged screen (composerReadScreen), joined.
 *
 * IT PAGES TO THE END, and that is not tidiness. composerReadScreen withholds
 * the continue affordance until the last page has been laid out once
 * (gui/composer_paged.go), and §11.7 MEASURED the census at 11 lines over 3
 * pages -- §8.3's heading and its rows begin on page 2, the apart-storage line
 * is on page 3. A walk that asserted the first frame would assert against the
 * wrong screen and then find the checkmark inert.
 *
 * The stop condition is the screen's OWN wrap (page 0 recurring), never a
 * count: an expected page count is an assertion for the call site, not a bound
 * on the loop. Inlined from shots_composer.js's readAllPages minus the
 * screenshots; the helpers there are not exported.
 */
async function readPages(where, maxPages = 20) {
  const pages = [];
  for (let i = 0; i < maxPages; i++) {
    const text = squash(window.shScreen());
    if (pages.length && text === pages[0]) break;   // wrapped to the first page
    if (pages.includes(text)) break;                // no forward progress
    pages.push(text);
    await tap(PAGE_BTN, 350);
  }
  if (pages.length >= maxPages) {
    throw new Error(`${where}: paged ${maxPages} times without the first page recurring, so the ` +
      `walk cannot know it reached the end.\nPages: ${JSON.stringify(pages)}`);
  }
  return { pages, joined: pages.join("") };
}

/**
 * The first8..last8 §8.3's census row for path `pathNo` carries.
 *
 * TWO FAILURES, NAMED APART, because this walk's two mutations produce exactly
 * one each: a row whose digest was dropped (the row matches, the group does
 * not) and a row whose digest was perturbed (the group matches and differs from
 * what the confirm modal drew, which the caller compares). Collapsing them into
 * one "row not found" would report a dropped digest as though §8.3's block had
 * never been drawn at all -- a different defect, in a different function.
 *
 * The row is `path %d  <kind> <first8..last8>  <form>`
 * (composerCopyPreimagePlateRow), and squash() removes its double spaces.
 *
 * THE KIND ARRIVED IN SPEC_hashlock_kinds §13.3, between the path number and
 * the digest, and this pattern did not follow it -- so the row was drawn
 * correctly and read as missing. Found by RUNNING this walk against the fold
 * that made the change; no Go test could see it, because the walk is the only
 * consumer of this row's shape.
 *
 * The kind group is optional (a pre-cycle frame still parses) and NOT captured:
 * callers compare the returned token against one the confirm modal drew, and
 * returning "sha2563cf5.." would read as a digest mismatch rather than a shape
 * change -- the exact confusion this function's own doc warns about above.
 */
function censusPlateToken(joined, pathNo, form, where) {
  const f = squash(form);
  const m = joined.match(new RegExp(
    `path${pathNo}(?:sha256|hash256|ripemd160|hash160)?([0-9a-f]{8}\\.\\.[0-9a-f]{8})?${f}`));
  if (m === null) {
    throw new Error(`${where}: the census carries no row for path ${pathNo} in the ${form} form, ` +
      `so §8.3's block did not report the plate that was accepted.\nCensus: ${JSON.stringify(joined)}`);
  }
  if (m[1] === undefined) {
    throw new Error(`${where}: the census row for path ${pathNo} carries NO digest, so the operator ` +
      `is handed a plate list they cannot read against the plates on the bench, and there is ` +
      `nothing to compare the confirm modal's token against.\nCensus: ${JSON.stringify(joined)}`);
  }
  return m[1];
}

/**
 * The kind screen (SPEC_hashlock_kinds §7.1), which sits between the §8i rule
 * modal and the material entry on both typed arms.
 *
 * `i` indexes gui.composerHashKinds -- 0 is sha256, the default. Row 0 is TAPPED
 * rather than pressed straight through, so the walk proves the row is reachable
 * by touch on the real panel; the SH2 has no directional buttons, and a row that
 * only a synthetic Down event can reach is a row no hand can reach (W-2).
 */
async function pickKind(i) {
  await waitFor("32-byte preimage");
  await chooseRow(i, null, "the hash kind");
}

/**
 * Back out of the confirm modal to `Which hash?`, dropping the phrase (§4.6).
 *
 * ONE LEG LONGER SINCE §7.1. H2 §4.6 had the phrase screen's Back going
 * straight to `Which hash?`; the kind screen is now in front of it, so Back
 * stops there first -- and the phrase is still dropped at that step, not this
 * one. Walking it as two taps is what proves the intermediate screen is real:
 * a single tap that happened to land on `Which hash?` would mean the kind
 * screen had been skipped.
 */
async function backToWhichHash() {
  await tap(BACK, 400);                       // confirm  -> method pick
  await waitFor("Which method?");
  await tap(BACK, 400);                       // method   -> phrase screen
  await waitFor("Hashlock phrase");
  await tap(BACK, 400);                       // phrase   -> the kind screen
  await waitFor("32-byte preimage");
  await tap(BACK, 400);                       // kind     -> Which hash?
  await waitFor("Type a hashlock phrase");
}

export async function run() {
  for (const fn of ["shScreen", "shTargets", "shTap", "shPress", "shRelease", "shSysw",
                    "shComposerPathHashes"]) {
    if (typeof window[fn] !== "function") {
      throw new Error(`${fn} missing -- stale or wrong emu.wasm; rebuild from the hashlock-h5 branch and serve on a FRESH port`);
    }
  }
  const out = { typed: null, control: null, mixed: null, hardened: null, ok: false };

  // An empty region: `Which hash?` then holds no payload rows, so the phrase
  // row is row 0 and the lead is the one this stage added.
  window.shSysw("none");
  await waitFor("Load it?");
  await tap(BACK, 500);                                    // SKIP
  await waitFor("SeedHammer");
  await goTo("Wallet Policy");
  await tap(CONFIRM, 500);
  await waitFor("Build a new policy");
  await chooseRow(1, "Which script?", "Build a new policy");
  await chooseRow(1, "Start from?", "Segwit (wsh)");       // a key-less path is wsh-only
  await chooseRow(0, "Add a spend path", "Build my own paths");
  await chooseRow(0, "What can spend on this path?", "Add a spend path");
  await chooseRow(1, "EXPERIMENTAL", "A hash, no keys");
  await hold(CONFIRM);                                     // §8a key-less consent
  const which = await waitFor("Type a hashlock phrase");
  must(which, "No hash record in the payload", "the no-payload lead (§4.1)");
  must(which, "ms hashlock on the host", "the no-payload lead names the host route");

  // ── 1. the anchor row, SHA-256 ────────────────────────────────────────────
  const { modal: typed } = await trial(ANCHOR, "sha256");
  must(typed, ANCHOR_SHA_H, "the anchor phrase's sha256 digest (corpus derivation[0].sha256_h)");
  must(typed, "One phrase per policy", "the confirm modal's reuse line");
  out.typed = squash(typed).slice(0, 220);
  await backToWhichHash();

  // ── 2. the negative control: one character short ──────────────────────────
  const { modal: control } = await trial(CONTROL, "sha256");
  mustNot(control, "b867db87", "the CONTROL phrase produced the anchor's digest -- the screen is not " +
    "reading the typed bytes, and every positive row above is worthless");
  out.control = squash(control).slice(0, 220);
  await backToWhichHash();

  // ── 3. the mixed-case row: nothing normalises the phrase (spec §2) ────────
  const { modal: mixed } = await trial(MIXED, "sha256");
  must(mixed, MIXED_SHA_H, "the mixed-case row's sha256 digest (corpus)");
  mustNot(mixed, "b867db87", "the mixed-case phrase produced the LOWERCASE row's digest -- the phrase " +
    "was case-folded somewhere, which spec §2 forbids");
  out.mixed = squash(mixed).slice(0, 220);
  await backToWhichHash();

  // ── 4. hardened, then HOLD: the digest is assigned and §4.5's ────────────
  //      reconciliation screen is reached.
  const { modal: hardened, firstFrame } = await trial(ANCHOR, "hardened");
  must(hardened, ANCHOR_HARD_H, "the anchor phrase's hardened digest (corpus derivation[0].hardened_h)");
  mustNot(hardened, "b867db87", "hardened produced the SHA-256 digest -- the method pick did nothing");
  out.hardened = squash(hardened).slice(0, 220);
  out.hardenedFirstFrame = firstFrame;
  // The token the modal DREW, parsed from its own frame -- not a constant. The
  // must() above has already pinned it to the corpus; this is the value the
  // stored digest is compared against after the hold.
  const displayed = drawnToken(hardened, "the hardened confirm modal");
  out.displayed = displayed;

  // ── the ORDER assertion, pinned to the confirm-modal frame ───────────────
  // The modal is up and the hold has not happened. Nothing may be stored yet:
  // a route that assigned at derivation time would leave the digest set even
  // when the operator reads it and presses Back.
  const before = pathHashes("with the confirm modal up, before the hold");
  if (before.length !== 1) {
    throw new Error(`the composition has ${before.length} path(s), want exactly 1 -- the walk built ` +
      `a different policy than it thinks.\nStored: ${JSON.stringify(before)}`);
  }
  if (before[0] !== null && before[0] !== undefined) {
    throw new Error("the path ALREADY holds a hash while the confirm modal is up: the digest is " +
      `assigned before the hold, so Back after reading it would leave it set (F-485).\n` +
      `Stored: ${JSON.stringify(before[0])}`);
  }
  out.storedBeforeHold = before[0];

  await hold(CONFIRM);

  // ── stored versus displayed, then stored versus the corpus ───────────────
  //
  // ORDER IS LOAD-BEARING. The screen comparison runs FIRST, against the token
  // parsed out of the modal's own frame, so spec §4.5(c) -- the stored hash
  // perturbed by one byte after assignment -- fails HERE and not at the corpus
  // check. The corpus check then stays as the oracle for what the value should
  // have been. Reversed, or compared against ANCHOR_HARD_H, this assertion has
  // no failing input at all: it would restate the corpus check.
  const after = pathHashes("after the hold");
  if (after[0] === null || typeof after[0] !== "object" || typeof after[0].digest !== "string") {
    throw new Error("the path holds NO hash after the hold: the digest the confirm modal " +
      `displayed was never assigned.\n  stored: ${JSON.stringify(after[0])}`);
  }
  // THE KIND, FIRST -- SPEC_hashlock_kinds §12 item 2. This journey composes a
  // sha256 hashlock, so `sha256` is the whole claim; what matters is that the
  // seam can now be WRONG here, which it could not be while it returned bare
  // hex (sha256 and hash256 are both 64 characters).
  if (after[0].kind !== "sha256") {
    throw new Error("the composition stored a hash of kind " + JSON.stringify(after[0].kind) +
      ", and this walk composed a sha256 one. The policy commits to a different " +
      "hash function than the operator chose.");
  }
  if (short8(after[0].digest) !== displayed) {
    throw new Error("the stored digest does not abbreviate to the token the confirm modal drew: " +
      "the screen showed one digest and the policy holds another.\n" +
      `  displayed: ${displayed}\n  stored:    ${after[0].digest} -> ${short8(after[0].digest)}`);
  }
  if (after[0].digest !== ANCHOR_HARD_FULL) {
    throw new Error("the STORED digest is not the corpus's hardened digest for this phrase.\n" +
      `  stored:   ${JSON.stringify(after[0].digest)}\n  corpus:   ${ANCHOR_HARD_FULL}`);
  }
  out.stored = after[0];

  const reconcile = await waitFor("run ms hashlock --kind", 20000);
  must(reconcile, "check the digest matches", "the reconciliation screen (§4.5)");
  // §1.5: the screen that asks for the comparison carries the operands.
  if (drawnToken(reconcile, "the reconciliation screen") !== displayed) {
    throw new Error("the reconciliation screen draws a DIFFERENT token than the confirm modal, " +
      "so the operator is asked to compare against a value they were never shown.\n" +
      `  confirm modal: ${displayed}\n  reconcile:     ${drawnToken(reconcile, "the reconciliation screen")}`);
  }
  must(reconcile, ANCHOR_HARD_H, "the reconciliation screen repeats the confirm modal's token");
  must(reconcile, "chars: " + ANCHOR.length, "the reconciliation screen repeats the confirm modal's char count");
  must(reconcile, "If they differ", "the reconciliation screen says what a mismatch means");
  out.reconcile = squash(reconcile).slice(0, 200);
  await tap(CONFIRM, 500);
  const list = await waitFor("Spend paths", 20000);
  must(list, "hash", "the path row after the hash was assigned");
  out.pathRow = squash(list).slice(0, 200);


  // ══ H6 §11.7: THE PREIMAGE PLATE ARM ═══════════════════════════════════════
  //
  // From the path list the four trials above left behind, to the Done census,
  // asserting that §8.3's row carries THE SAME first8..last8 the confirm modal
  // carried. `displayed` is the token parsed out of the modal's own frame, so
  // this is one screen against another and not a constant against itself.
  //
  // H5 §4.1'S DOCTRINE BINDS: a walk may read state only to assert that what the
  // screen shows equals what is stored, and it never drives through a hook. So
  // the census is asserted from the SCREEN and Task 6's goldens assert the
  // plate; no third hook carrying a preimage is added here.

  // ── (a) a SECOND, KEYED path -- NORMATIVE, not convenience ────────────────
  //
  // md.Compose refuses a wholly key-less composition ("every path is key-less;
  // at least one path must hold a key", md/compose.go), so the ONE hashed
  // key-less path the trials above built cannot reach Done at all: it stops at
  // a refusal, not at a census, and this arm would assert against a screen that
  // never draws. The path is left UNSEATED, which is §12 item 3's own shape and
  // what collapses the form choice to a single notice below.
  await chooseRow(1, "What can spend on this path?", "Add a spend path");
  await chooseRow(0, "Path 2: how many keys?", "Keys");
  await chooseRow(2, "Path 2: how many must sign?", "n = 3");
  await chooseRow(1, "Path 2: 2-of-3", "k = 2");
  const twoPaths = window.shScreen();
  must(twoPaths, "Path 1: hash only", "the hashed key-less path survived adding a second one");
  must(twoPaths, "Path 2: 2-of-3", "the second, keyed path");
  out.paths = squash(twoPaths).slice(0, 200);

  // ── (b) Done -> the Template screen ───────────────────────────────────────
  //
  // Done is the LAST row, read off the frame rather than counted: the list gains
  // a row per path and drops "Add a spend path" at the cap, so an index computed
  // here would address a different action on a different list.
  const listRows = window.shTargets().length;
  await chooseRow(listRows - 1, "Template-ID", "Done");
  mustNot(window.shScreen(), "Sorted keys, or your order?",
    "the key-order question was asked on a TWO-path list (composerSortedIsLegal)");
  const stub = await readPages("the Template screen");
  out.stubPages = stub.pages.length;
  await tap(CONFIRM, 500);

  // ── (c) unseated, then the consent ────────────────────────────────────────
  await waitFor("Seat keys into this template?");
  await chooseRow(0, "Review", "Engrave a key-less template");
  const consent = await readPages("the Review screen");
  must(consent.joined, "Path 1: KEY-LESS (EXPERIMENTAL)", "the consent's key-less path");
  must(consent.joined, "Path 2: 2-of-3", "the consent's keyed path");
  // The THIRD screen to carry the token, and the first one that is not part of
  // the hashlock flow at all: §7e's consent renders it from the composition, so
  // a digest that survived the hold but not the composition fails here.
  const consentToken = drawnToken(consent.joined, "the Review screen");
  if (consentToken !== displayed) {
    throw new Error("the consent screen draws a DIFFERENT token than the confirm modal, so the " +
      "policy being consented to is not the one whose digest the operator read.\n" +
      `  confirm modal: ${displayed}\n  consent:       ${consentToken}`);
  }
  out.consentToken = consentToken;
  await tap(CONFIRM, 500);
  await waitFor("Nothing outside this device");
  await hold(CONFIRM);

  // ── (d) the form choice COLLAPSES on an unseated composition ──────────────
  const formNotice = await waitFor("No slot is seated", 20000);
  must(formNotice, "there is a template and nothing else", "the collapsed form notice");
  await tap(CONFIRM, 500);

  // ── (e) step (A): ACCEPT a preimage plate (§5.3) ──────────────────────────
  //
  // The pick screen is per HELD digest a CURRENT path carries. Trials 1-3 were
  // backed out at the confirm modal and hold nothing, so there is exactly one.
  const pick = await waitFor("Preimage plate", 30000);
  must(pick, "path 1", "the pick lead names the path the digest is on");
  must(pick, "phrase: " + ANCHOR.length + " characters", "the pick lead's masked phrase length");
  must(pick, "method: hardened", "the pick lead's method");
  // §5.3 item 7: MASKED, and never revealed on this screen.
  mustNot(pick, "battery staple", "the pick screen REVEALED the phrase it is supposed to mask");
  mustNot(pick, ANCHOR, "the pick screen REVEALED the phrase it is supposed to mask");
  const pickToken = drawnToken(pick, "the preimage pick screen");
  if (pickToken !== displayed) {
    throw new Error("the pick screen offers a plate for a DIFFERENT digest than the confirm modal " +
      "drew, so the operator would accept a plate for a preimage they never saw.\n" +
      `  confirm modal: ${displayed}\n  pick screen:   ${pickToken}`);
  }
  for (const r of ["preimage string", "phrase + method", "phrase + method + QR",
                   "do not cut this preimage"]) {
    must(pick, r, "§5.3's row set on the pick screen");
  }
  out.pick = squash(pick).slice(0, 220);
  // Row 0 is `preimage string`, the default form (decision 1). It is the one
  // form that needs no §8.5 QR confirm, so ACCEPTING is one decision and the
  // census below reports exactly it.
  await chooseRow(0, "Plates To Cut", "preimage string");

  // ── (f) step (B): the census REPORTS what (A) decided (§8.3) ──────────────
  const census = await readPages("the Plates To Cut census");
  must(census.joined, "Plus 1 preimage plate(s), cut first and NOT part of this backup:",
    "§8.3's heading over the accepted plates");
  must(census.joined, "Keep each preimage plate apart from the policy plates and from the others.",
    "§8.3's apart-storage line");
  mustNot(census.joined, "battery staple", "the census printed the PHRASE");
  const censusToken = censusPlateToken(census.joined, 1, "preimage string",
    "the Plates To Cut census");
  if (censusToken !== displayed) {
    throw new Error("§8.3's census row carries a DIFFERENT first8..last8 than the confirm modal " +
      "drew: the operator is handed a plate list they cannot read against the digest they wrote " +
      "down, and the plate about to be cut first is identified by a value nothing else showed " +
      "them.\n" +
      `  confirm modal: ${displayed}\n  census row:    ${censusToken}`);
  }
  out.censusPages = census.pages.length;
  out.censusToken = censusToken;
  out.census = census.joined.slice(0, 420);

  // ok is SET, never recomputed (§4.4). Every assertion above throws, so
  // reaching this line is the whole of the result; restating four of them here
  // -- as this walk used to -- reports a subset of what already passed and
  // silently omits the rest, including both stored-versus-displayed checks.
  out.ok = true;
  return out;
}

/**
 * SPEC_hashlock_kinds §12 ITEM 2, as its own entry point:
 *
 *   const w = await import("./walk_hashlock_phrase.js");
 *   await w.runKindTrial();
 *
 * "An emulator walk composes a non-sha256 hashlock on the device AND ASSERTS,
 * THROUGH THE KIND-AWARE HOOK, that the composition stores that kind and the
 * §10 KAT row's digest for that kind."
 *
 * ITS OWN FUNCTION, NOT A TRIAL APPENDED TO run(). Measured, by trying it: a
 * ripemd160 trial placed mid-run REPLACES path 1's hash, and the H6 arm
 * downstream compares the consent screen's token against the digest the
 * hardened trial left there -- so it failed with "confirm modal: 3cf5d421.. /
 * consent: 09e7bb50..", a mismatch the walk itself caused. Appended after that
 * arm instead, the flow sits on the Plates To Cut census, which offers no path
 * rows to tap. An acceptance that has to be threaded through another walk's
 * state is one nobody will keep running.
 *
 * WHY THIS COULD NOT BE ASSERTED BEFORE: until the seam returned
 * {kind, digest}, sha256 and hash256 were both 64 hex through it and no walk
 * could tell one stored kind from another. §12's own words: "a gate which
 * cannot fail is not a gate."
 */
export async function runKindTrial() {
  for (const fn of ["shScreen", "shTargets", "shTap", "shPress", "shRelease", "shSysw",
                    "shComposerPathHashes"]) {
    if (typeof window[fn] !== "function") {
      throw new Error(`${fn} missing -- stale or wrong emu.wasm; serve on a FRESH port`);
    }
  }
  window.shSysw("none");
  await waitFor("Load it?");
  await tap(BACK, 500);                                    // SKIP
  await waitFor("SeedHammer");
  await goTo("Wallet Policy");
  await tap(CONFIRM, 500);
  await waitFor("Build a new policy");
  await chooseRow(1, "Which script?", "Build a new policy");
  await chooseRow(1, "Start from?", "Segwit (wsh)");       // a key-less path is wsh-only
  await chooseRow(0, "Add a spend path", "Build my own paths");
  await chooseRow(0, "What can spend on this path?", "Add a spend path");
  await chooseRow(1, "EXPERIMENTAL", "A hash, no keys");
  await hold(CONFIRM);                                     // §8a key-less consent
  await waitFor("Type a hashlock phrase");

  const { modal } = await trial(ANCHOR, "hardened", KIND_ROW_RIPEMD160);
  must(modal, "ripemd160", "the confirm modal names the kind it derived (§13.2)");
  await hold(CONFIRM);

  const stored = pathHashes("after the hold, ripemd160 trial");
  const last = stored[stored.length - 1];
  if (last === null || typeof last !== "object") {
    throw new Error("the ripemd160 path holds no hash after the hold.\n" +
      `  stored: ${JSON.stringify(stored)}`);
  }
  if (last.kind !== "ripemd160") {
    throw new Error("the composition stored kind " + JSON.stringify(last.kind) +
      " for a path composed at ripemd160. The policy commits to a DIFFERENT HASH " +
      "FUNCTION than the operator chose, and the script it lowers to is not the " +
      "one the confirm modal described.");
  }
  // THE CORPUS'S DIGEST, NOT THE DEVICE'S. Same phrase, same method, a
  // different kind -- so ripemd160 of the wrong preimage fails here, and so
  // does hash160 where ripemd160 was asked for. Comparing against a value the
  // device supplied would be the tautology this file warns about for sha256.
  // WIDTH FIRST, THEN VALUE -- and the order is the whole point. Written the
  // other way round (it was), the length check sits BELOW an equality against a
  // 40-character constant and can never fail: a padded 64-character digest is
  // caught by the equality, and the length line is dead code advertising §7.3
  // coverage it does not add. Checking width first gives the padding case its
  // own failing input and its own message, which is what names the defect.
  if (last.digest.length !== 40) {
    throw new Error(`a ripemd160 digest reached the seam as ${last.digest.length} hex ` +
      `characters, not 40 -- the alloc-gate padding is observable again (§7.3).\n` +
      `  stored: ${last.digest}`);
  }
  if (last.digest !== ANCHOR_HARD_RIPEMD160) {
    throw new Error("the stored ripemd160 digest is not the corpus's value for this " +
      `phrase and method.\n  stored: ${last.digest}\n  corpus: ${ANCHOR_HARD_RIPEMD160}`);
  }
  return { ok: true, kind: last.kind, digest: last.digest, modal: squash(modal).slice(0, 200) };
}
