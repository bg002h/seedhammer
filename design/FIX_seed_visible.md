# FIX: a typed seed is always visible on the device (hashlock phrase and free-text plate keyboards)

**Status: no open product points** (STOP-1 and STOP-2 were ruled by the coordinator 2026-12-09, provisional pending
Brian, and are folded in below: STOP-1 yes, STOP-2 no change).

**Small track** (one Opus review round). Class: input (a holder who cannot see a seed they type makes mistakes; not a
secret fix). Author: Claude Opus 5.5 (claude-opus-5-5), 2026-12-09. Base: seedhammer `origin/main` c311dcd; anchors
are at that base unless stated. Location: `design/FIX_seed_visible.md` with the reference implementation
`design/FIX_seed_visible-probe.diff` (c311dcd to GREEN), as the fork's other FIX documents.

**Ruling (Brian 2026-12-09, verbatim):** "A user must be able to see a seed they type anywhere and everywhere.
Otherwise they will make a mistake." Coordinator rulings that bind this FIX (coordinator
`memory/seed-input-always-visible-1209.md`): Q1, the hashlock phrase counts as a seed; gui S3, a seed field has no
hide toggle; and the device ruling (coordinator 2026-12-09, provisional, on Brian's MORNING LIST): every on-device
keyboard that takes a seed shows its readout in cleartext from the first character and has no show/hide key;
passphrase keyboards are not changed (masked by default, with their `show` key). Fold rulings (coordinator
2026-12-09, same file, "Device"): STOP-1 yes, the free-text plate keyboards are seed keyboards (a seed phrase is typed
there, free-text spec §9); STOP-2 no, screens that only display a phrase stay as they are. Why this FIX exists: coordinator
`agent-reports/review-fixdoc-seed-visible-tk-1209.md` I2 (no FIX owned the device site or the tk manual sentence
that promises it).

## 1. The defect

(The hashlock phrase site first; the free-text keyboards share the same masked default and `show` key, built by
`NewTextKeyboard` at `freetext_flow.go:991` and `NewLineKeyboard` at `:1150`, measured in §6, SV-SH-05..07.)

`gui/composer_hashlock.go:346`: `hashlockPhraseFlow` builds the phrase keyboard with `NewPassphraseKeyboard(ctx)`.
`newPPKeyboard` ends with `Clear()`, which sets `revealed = false` (`gui/passphrase_keyboard.go:250`), and
`Layout` then draws one `*` per character (`:440-441`). The function row carries a `show` key
(`:141`, `ppReveal`) that toggles the readout (`:279-280`). So a typed hashlock phrase, a seed under Q1, is masked
by default. Measured on c311dcd (§6, SV-SH-01): ten typed characters draw `**********`.

The tk manual promises the same behaviour: `docs/manual/src/40-cli-reference/43-ms.md:640-641` ("The keyboard's
readout line above the keys is masked by default ...") and `:521-522` ("the function row is page-cycle, `space`,
`show` and backspace."). The mnemonic-engrave H2 spec says the same at `design/SPEC_hashlock_H2_device.md:204-205`
and `:211-212`.

## 2. Rules (decided here; §7 maps each to its rows)

- **D1** The hashlock phrase keyboard draws the phrase in cleartext from the first character, on every page, at
  every length (the existing tail clamp is kept), and on re-entry with a restored phrase (Back from `Which method?`).
- **D2** The hashlock phrase keyboard has no show/hide key on any page: its function row is page-cycle, `space`,
  backspace. The key is removed, not drawn inert.
- **D3** Every passphrase keyboard is unchanged: masked by default, `show` key at function-row index 2, the key
  reveals (`passphrase_flow.go:75` `passphraseEntryFlow`; `gui.go:927` `passphraseFlowTitled`, which
  `sysw_source.go:118` also reaches).
- **D4** Every public-value keyboard is unchanged: cleartext with the reveal key reading `hide`
  (`NewAddressKeyboard` at `verify_address.go:47`, `bip85.go:183` and its re-prompt `:199`,
  `passphrase_flow.go:255`).
- **D5** The change is local to the seed sites: `NewPassphraseKeyboard` and `NewAddressKeyboard` build exactly what
  they build today.
- **D6** The tk manual and the H2 spec say what the device does (§9).
- **D7** (STOP-1, ruled yes) The free-text plate keyboards are seed keyboards: the body (`ftTextEntryFlow`,
  `freetext_flow.go:991`, `NewTextKeyboard`) and Title and Footer (`ftLineEntryFlow`, `:1150`, `NewLineKeyboard`) draw
  the typed text in cleartext from the first character on every page, and have no show/hide key (removed, not drawn
  inert). They keep everything else: the newline key (both), the gear (body only), the `n/N` and lines-used readouts,
  Clear, Back, OK. `NewTextKeyboard` and `NewLineKeyboard` are called only from those two flows
  (`TestOnlyTheFreeTextProgramBuildsATextKeyboard`), so the two constructors themselves pass `seed = true`; no new
  constructor.

Scope boundary (STOP-2, ruled no change): the ruling covers what the user TYPES. Screens that only DISPLAY a phrase
stay as they are: the preimage-plate pick lead and the `Hash lock` confirm print `phrase: <n> characters`, never the
phrase (mnemonic-engrave `SPEC_hashlock_H6_preimage_plates.md` §5.3 item 7; `composer_preimage_plate.go:141-151`).
`TestComposerPreimagePlatePickIsMaskedAndNeverRevealsThePhrase` is unchanged.

## 3. Holder-visible changes (complete list)

1. On the `Hashlock phrase` screen the readout above the keys shows the typed phrase, not asterisks.
2. On that screen the function row has three keys (page-cycle, `space`, backspace); the `show`/`hide` key is gone.
3. On the free-text `Text`, `Title` and `Footer` screens the readout shows the typed text, not asterisks.
4. On those screens the `show`/`hide` key is gone: the `Text` function row is page-cycle, `space`, backspace,
   `nl`, gear (five keys, was six); the `Title` and `Footer` function row is page-cycle, `space`, backspace, `nl`
   (four keys, was five). The function row is narrower (page 0 of `Text`: 251 px, was 328 px).

No new on-screen text. Nothing else on the device changes.

## 4. Code changes (builder applies; reference implementation: `design/FIX_seed_visible-probe.diff`)

### 4.1 `gui/passphrase_keyboard.go`

- `PassphraseKeyboard` gains a field `seed bool` (comment: a seed keyboard's readout is cleartext from the first
  character, it has no reveal key, and `Clear` keeps it cleartext; cites the ruling and this FIX).
- New constructor `NewSeedKeyboard(ctx *Context) *PassphraseKeyboard`, after `NewPassphraseKeyboard`: returns
  `newPPKeyboard(ctx, false, false, true)`. Doc comment: for a value that is a seed (the hashlock phrase); cleartext
  readout, no reveal key (page-cycle, space, backspace); passphrase keyboards are not seed keyboards.
- `newPPKeyboard(ctx, newline, settings bool)` becomes `newPPKeyboard(ctx, newline, settings, seed bool)`; it sets
  `k.seed = seed` before anything else; when `seed`, the reveal key is dropped from each page's function row before
  sizing and positioning (`fr = append(fr[:2], fr[3])`), so the row is laid out without it. `NewPassphraseKeyboard` passes
  `false`; `NewSeedKeyboard` passes `true`; `NewTextKeyboard` and `NewLineKeyboard` pass `true` (D7), and their doc
  comments say so (`NewTextKeyboard` is "NewSeedKeyboard plus a newline key and the gear").
- The two comments in the newline and settings branches (`passphrase_keyboard.go`, "APPENDED, never inserted: ... the reveal
  key is at index 2" and "the reveal key's index is asserted") gain "(on a keyboard that has one)", since a seed text
  keyboard has no reveal key and `nl` sits at index 3 (probe diff).
- `Clear()`: `k.revealed = false` becomes `k.revealed = k.seed`.
- `commit`, `case ppReveal`: toggles only when `!k.seed` (no seed keyboard draws the key; this keeps a seed from
  ever being masked if one is added later).

### 4.2 `gui/composer_hashlock.go:346`

`kbd := NewPassphraseKeyboard(ctx)` becomes `kbd := NewSeedKeyboard(ctx)`, with a two-line comment naming this FIX.
The `hookPPWidget("kbd", kbd)` registration is unchanged (the type is still `*PassphraseKeyboard`).

### 4.3 Comments left as they are

`composer_hashlock.go:401-403`, `:419-420` and `composer_copy.go:836-840` describe measurements taken when the
readout was masked (F-481, the lead-band geometry); they stay true as history and are not edited.
`composer_preimage_plate.go:141-145` cites the `show` key of `passphrase_keyboard.go`, which still exists on the
passphrase keyboards; unchanged (its masking rule is STOP-2, ruled no change).

### 4.4 `gui/freetext_proof.go:537-538`

The comment sentence "the trap it named is unreachable anyway, because NewTextKeyboard starts unrevealed and the
readout extracts as asterisks, never as TEXTPROOF!. Tests that need ..." becomes a comment that says the trap WAS
unreachable while the keyboard started unrevealed, that since this FIX the readout is cleartext so the trap is
reachable again (a further reason for the title `Test Pattern`), and then the unchanged "Tests that need to know
whether the prompt went up ..." sentence. Comment only; no behaviour change (`TestProofNeedsTheWholeField` and the
other proof tests are green on the GREEN tree).

### 4.5 `cmd/emu/walk_hashlock_phrase.js` (the build makes this change; in the probe diff)

Removing the reveal key re-centres the function row, so the page-cycle key moves from x 116..169 to 153..209 and `space`
to 216..294 (measured, review r1 I1). `const PP_PAGE_CYCLE = [130, PP_FN_Y];` becomes
`const PP_PAGE_CYCLE = [180, PP_FN_Y];   // seed keyboard: page-cycle x=153..209 on every page`;
`const PP_SPACE = [216, PP_FN_Y];` becomes `const PP_SPACE = [255, PP_FN_Y];        // page 0's space key, x=216..294 on the seed keyboard`;
the comment sentence "`show` reveals nothing to read a character back from" becomes "there is no reveal key (a seed
keyboard, design/FIX_seed_visible.md)"; "The page-cycle and reveal keys were found the same way, tapping along y=290."
becomes "The page-cycle and space keys were re-measured for the seed keyboard (FIX_seed_visible), tapping along y=290."
Without it the H2 acceptance walk fails as printed (it types page-0 letters where capitals were wanted and throws on the
mixed-case digest).

### 4.6 `cmd/emu/shots_operator.js` (seedhammer; in the probe diff) and the mnemonic-engrave journey (docs PR)

The free-text `space` key is now x=178..256, so the walk's `KEY_SPACE = [175, 290]` misses and every space is silently
dropped (the `squash` check strips whitespace, so it still passes). Seedhammer, in the probe diff:
`const KEY_SPACE = [175, 290];` becomes `const KEY_SPACE = [215, 290];   // free-text seed keyboard: space x=178..256 (FIX_seed_visible)`;
`const KEY_SHOW = [260, 290];`, the `await tap(KEY_SHOW, 400);` step and the `k09-revealed.png` shot are deleted, and the
`squash` check runs on the k08 screen instead; "covers 19 shots" becomes "covers 18 shots" and `taken.length === 19`
becomes `=== 18`; the header sentences "the masked text field and its reveal" and "being filled, masked and revealed" become
"the text field, shown as typed" and "being filled". mnemonic-engrave (routed with S1/S2, §9): `design/journeys/build_pdf.py:478`
`shot('k08-typed.png','Text entry masks by default')` becomes `shot('k08-typed.png','Text entry shows what you type')`
(coordinator ruling 2026-12-09; one WORDING_REVIEW row, PROPOSED); the `show` caption at `:479` (`k09-revealed.png`) is
deleted with its shot; `design/journeys/capture_operator.py:42` drops `"k09-revealed.png", `; the published
`design/journeys/SeedHammer-II-operator-journey.pdf` is rebuilt.

## 5. Tests

### 5.1 Sweep: every text-entry keyboard at c311dcd

Host tools were swept too: no `x/term`, termios or echo control exists anywhere in the Go tree, and `cmd/biptool`
reads seeds from stdin with echo untouched (visible), so no host tool masks a seed.

Only `PassphraseKeyboard` can mask (`passphrase_keyboard.go:440-441` is the one `strings.Repeat("*", ...)` in
non-test gui code). The `Keyboard` type (`gui.go:1474`) has no readout of its own; its flows draw the fragment as
typed.

| Site (c311dcd) | Constructor | Value | Class | Today | This FIX |
|---|---|---|---|---|---|
| `composer_hashlock.go:346` `hashlockPhraseFlow` | `NewPassphraseKeyboard` | hashlock phrase | seed (Q1) | masked, `show` key | **change** (D1, D2): SV-SH-01..04 |
| `passphrase_flow.go:75` `passphraseEntryFlow` | `NewPassphraseKeyboard` | passphrase (engrave program) | passphrase | masked, `show` key | pin SV-SH-P1 |
| `gui.go:927` `passphraseFlowTitled` (also `sysw_source.go:118`) | `NewPassphraseKeyboard` | BIP-39 / SLIP-39 / sysw passphrase | passphrase | masked, `show` key | pin SV-SH-P2 |
| `passphrase_flow.go:255` `fingerprintEntryFlow` | `NewAddressKeyboard` | fingerprint | public | cleartext, `hide` key | pin SV-SH-P5 |
| `verify_address.go:47` `typeAddressFlow` | `NewAddressKeyboard` | address | public | cleartext, `hide` key | pin SV-SH-P3 |
| `bip85.go:183`, re-prompt `:199` `bip85IndexEntryFlow` | `NewAddressKeyboard` | child index | public | cleartext, `hide` key | pin SV-SH-P4 |
| `freetext_flow.go:991` `ftTextEntryFlow` | `NewTextKeyboard` | free-text plate body | seed (STOP-1 yes) | masked, `show` key | **change** (D7): SV-SH-05, SV-SH-06 |
| `freetext_flow.go:1150` `ftLineEntryFlow` (Title, Footer) | `NewLineKeyboard` | free-text title/footer | seed (STOP-1 yes) | masked, `show` key | **change** (D7): SV-SH-07 |
| `gui.go:1086` `inputWordsFlow` (and every caller: seed, seedxor, derive_xpub, plate_verify, unlock_kdf) | `NewKeyboard(wordKeys)` | BIP-39 words | seed | cleartext, no mask path | unchanged |
| `sysw_load.go:119` (via `inputWordsFlow`, title `Passphrase`) | `NewKeyboard(wordKeys)` | sysw passphrase as words | passphrase | cleartext, no mask path | unchanged (D3 changes nothing) |
| `gui.go:1274` `inputCodex32Flow` (`newCodex32Keyboard`, `codex32_polish.go:265`) | `NewKeyboard(codex32Keys)` | ms1 / m*1 strings | seed | cleartext, no mask path | unchanged |
| `gui.go:1369` `inputSLIP39Flow` | `NewKeyboard(wordKeys)` | SLIP-39 words | seed | cleartext, no mask path | unchanged |
| `composer_hash.go:238` `composerHexEntry` | `NewKeyboard(composerHexKeys)` | hash digest (`Type a digest`) | public | cleartext, no mask path | unchanged |
| `composer_digitpad.go:42` `composerDigitEntry` | `NewKeyboard(composerDigitKeys)` | timelock numbers | public | cleartext, no mask path | unchanged |

### 5.2 New file `gui/seed_visible_test.go` (untagged; runs in both suites)

Helper `svHashlockPhraseScreen` walks `runComposerHashEdit` to `Hashlock phrase` (the route
`TestHashlockPhraseScreenKeepsTheReadoutBudget` takes) and returns the harness and the registered keyboard. The
typed value `svPhrase = "tqzvkxwjmp"` is ten page-0 letters no key row spells, so a match in the drawn frame is
the readout.

- **SV-SH-01 `TestSeedVisibleHashlockPhraseReadoutIsCleartext`**: type `svPhrase`, reach `10/100`; the frame has
  no `*` and contains `tqzvkxwjmp`.
- **SV-SH-02 `TestSeedVisibleHashlockKeyboardHasNoShowKey`**: no key on any of the four pages has action
  `ppReveal`; on each page (cycled by touch) the frame draws neither `show` nor `hide`.
- **SV-SH-03 `TestSeedVisibleHashlockRestoredPhraseIsCleartext`**: type, OK, reach `Which method?`, Back, reach
  `10/100`; no `*`, contains `tqzvkxwjmp`.
- **SV-SH-04 `TestSeedVisibleHashlockLongPhraseTailIsCleartext`**: type `svPhrase` x10, reach `100/100`; no `*`,
  contains the last twenty typed characters.
- **SV-SH-P1 `TestSeedVisiblePinPassphraseEntryMaskedWithShowKey`** (`startPPEntry`): type `qzxv`; frame has
  `****`, not `qzxv`, and `show`; tapping the reveal key draws `qzxv` and `hide`.
- **SV-SH-P2 `TestSeedVisiblePinPassphraseFlowMaskedWithShowKey`** (`skipUnderRefugium(t,
  refugiumSkipPassphrase)`, as `TestPassphraseFlow`): `passphraseFlowTitled`, runes `qzxv`; `****`, not `qzxv`,
  `show`.
- **SV-SH-P3 `TestSeedVisiblePinAddressEntryCleartext`**: `typeAddressFlow`, runes `qzxv`; `qzxv`, no `*`, `hide`.
- **SV-SH-P4 `TestSeedVisiblePinBip85IndexCleartext`** (in `synctest.Test`, as `TestBip85IndexEntryFlow`): runes
  `qzxv` cleartext with `hide`; OK, the refusal, dismiss; on the re-created keyboard runes `vxzq` cleartext with
  `hide`.
- **SV-SH-P5 `TestSeedVisiblePinFingerprintEntryCleartext`**: both `ppSeedFP` and `ppCombinedFP`
  (`startPPFingerprint`), type `deadbeef`; cleartext with `hide`.
- **SV-SH-P6 `TestSeedVisiblePinKeyboardConstructors`**: `NewPassphraseKeyboard` starts `revealed=false`,
  `NewAddressKeyboard` `revealed=true`, both with `ppReveal` at function-row index 2 on every page.

- **SV-SH-05 `TestSeedVisibleFreeTextBodyReadoutIsCleartext`** (`startFT`, `ftPastQR`): type `svPhrase` on the `Text`
  screen; the frame has no `*` and contains `tqzvkxwjmp`.
- **SV-SH-06 `TestSeedVisibleFreeTextBodyKeyboardHasNoShowKey`**: on each of the four pages (cycled by touch) the
  `Text` keyboard has no `ppReveal` key and the frame draws neither `show` nor `hide`; the gear and the newline key
  are still there.
- **SV-SH-07 `TestSeedVisibleFreeTextTitleAndFooterAreCleartextWithNoShowKey`**: for `Title` and for `Footer`: type
  `svPhrase`; no `*`, contains `tqzvkxwjmp`; no reveal key and no `show`/`hide` on any page; the newline key is
  present and the gear is absent.

### 5.3 Tests that change

- `gui/composer_hashlock_test.go:1182-1207` `TestHashlockPhraseScreenDrawsTheMaskedReadout` (counted `*` >= 10)
  is **renamed** `TestHashlockPhraseScreenDrawsTheReadout` and asserts `uiHas(frame, "abcdefghij")` (message: `the
  phrase screen does not draw the 10 typed characters; the readout is not drawn (F-481). frame: %q`); the comment
  gains the sentence that the readout is cleartext under this FIX, and its MUTATION line reads "the typed
  characters are not in the frame". Its F-481 mutation (restore `content, _ = content.CutBottom(8)`) still fails it.
- `gui/composer_hashlock_geometry_test.go:150-151`, `TestHashlockPhraseScreenKeepsTheReadoutBudget` message only:
  "clamps every rune away, so nothing is masked, nothing is revealed, and the `show` key is a dead control (F-481)"
  becomes "clamps every rune away, so the typed phrase is not drawn at all (F-481)". The measurement is unchanged
  (the readout's one-line height is the same for `*` and letters).
- `gui/text_keyboard_test.go` (free-text keyboard shape; the grep for every free-text test that reads the readout or
  the function row found only this file, the others read the `n/N`, `lines` and `mm` text, which does not change):
  - `TestTextKeyboardConstruction`: five function-row keys `{page-cycle, space, backspace, newline, settings}` (was
    six with `ppReveal` at index 2); asserts no key has action `ppReveal`; `nl` is at index 3, the gear at index 4;
    the newline commit uses index 3.
  - `TestNewlineLabelHasATapTarget`: `nl` at index 3, backspace at index 2; the pinned `Text` function-row width is
    251 px (was 328 px; measured on the GREEN tree).
  - `TestTextKeyboardFunctionRowFitsPanel`, `TestTextKeyboardEveryKeyReachableByTouch`,
    `TestNewlineKeyTypesANewlineByTouch`, `TestTextKeyboardRunesAllDecodeInTheEngravingFace`,
    `TestGearIsOnTheTextKeyboardOnly`,
    `TestGearIsNotOnTheTitleOrFooterScreens`, the `freetext_clear_test.go` rows: pass unchanged.
  - `TestOnlyTheFreeTextProgramBuildsATextKeyboard` (M1): the condition becomes
    `if strings.Contains(string(src), "NewTextKeyboard(") || strings.Contains(string(src), "NewLineKeyboard(") {` and the message
    reads `NewTextKeyboard or NewLineKeyboard is constructed in %v, want only freetext_flow.go`, so a later passphrase screen
    built with either constructor fails it (checked: with `passphrase_flow.go:75` mutated to `NewLineKeyboard(ctx)` it FAILs
    naming `[freetext_flow.go passphrase_flow.go]`; it passes on the GREEN tree).
- `cmd/emu/walk_hashlock_phrase.js` (§4.5) and `cmd/emu/shots_operator.js` (§4.6): constants, comments and the shot count;
  no Go test pins them, the emulator walks are their gate (§8).
- `gui/freetext_proof.go:537-538`: comment only (§4.4).
- Unchanged and still green (grep of `revealed`, `ppReveal`, `"show"`, `"hide"` and asterisk pins in gui tests):
  `passphrase_keyboard_test.go` (`NewPassphraseKeyboard` only: construction with four function keys and the reveal
  key at index 2, `Clear` resetting `revealed` to false, the toggle, the masked/revealed render, the key sizing),
  `text_keyboard_test.go` (`NewPassphraseKeyboard`, `NewAddressKeyboard`, the text keyboards; the 253 px passphrase
  function-row width), `passphrase_flow_test.go:399-445` and `:1347` (passphrase entry, masked and revealed),
  `passphrase_passproof_test.go:752` (`NewAddressKeyboard`). `freetext_proof.go:538` is a comment; unchanged
  (STOP-1).

## 6. RED and GREEN rows (go1.26.4 at `~/.local/go/bin`, `GOTOOLCHAIN=local CGO_ENABLED=0`, GOTMPDIR outside the worktree)

For a new shard run set both `TMPDIR` and `GOTMPDIR` to the same writable directory outside the worktree (see the spill-path check below). The heading records the original toolchain. The Nix shell also passed with Go 1.26.3.

Command: `go test ./gui/ -run '^TestSeedVisible' -count=1 -v`.

- **RED on c311dcd plus `gui/seed_visible_test.go` only**, rc=1 (4 FAIL, 6 PASS):
  - `seed_visible_test.go:48: the hashlock phrase readout drew 10 asterisks for 10 typed characters; a typed seed is shown in cleartext. frame: "qwertyuiopasdfghjklzxcvbnmABCspaceshow**********Thisscreendoesthathashingforyou.Useaphraseyouhaveneverusedanywhereelse.10/100forsha256Hashlockphrase"`
  - `seed_visible_test.go:52: the hashlock phrase readout does not show the typed "tqzvkxwjmp". frame: ...`
  - `--- FAIL: TestSeedVisibleHashlockPhraseReadoutIsCleartext`
  - `seed_visible_test.go:64: hashlock phrase keyboard page 0 has a show/hide key (label "show"); a seed keyboard has none` (and pages 1, 2, 3)
  - `seed_visible_test.go:73: hashlock phrase screen page 0 draws a "show" key. frame: "qwertyuiopasdfghjklzxcvbnmABCspaceshowThisscreen..."` (and pages 1, 2, 3)
  - `--- FAIL: TestSeedVisibleHashlockKeyboardHasNoShowKey`
  - `seed_visible_test.go:96: the restored hashlock phrase drew 10 asterisks; a typed seed is shown in cleartext. frame: ...` and `:99: the restored hashlock phrase readout does not show "tqzvkxwjmp"`
  - `--- FAIL: TestSeedVisibleHashlockRestoredPhraseIsCleartext`
  - `seed_visible_test.go:110: a 100-character hashlock phrase drew 56 asterisks; a typed seed is shown in cleartext.` and `:113: the clamped readout does not end in the typed tail "tqzvkxwjmptqzvkxwjmp"`
  - `--- FAIL: TestSeedVisibleHashlockLongPhraseTailIsCleartext`
  - PASS: SV-SH-P1..P6 (the pins hold on the base).
- **RED for STOP-1 on c311dcd plus `gui/seed_visible_test.go` only** (the free-text rows; command
  `go test ./gui/ -run '^TestSeedVisibleFreeText' -count=1 -v`), rc=1, 3 FAIL:
  - `seed_visible_test.go:279: the free-text body readout drew 10 asterisks for 10 typed characters; ...` frame
    `"qwertyuiopasdfghjklzxcvbnmABCspaceshownl**********6.0mm1/24linesText"`; `:282: ... does not show the typed "tqzvkxwjmp"`
  - `--- FAIL: TestSeedVisibleFreeTextBodyReadoutIsCleartext`
  - `seed_visible_test.go:292: free-text body keyboard page 0 has a show/hide key; a seed keyboard has none` and
    `free-text body screen page 0 draws a "show" key` (and pages 1, 2, 3)
  - `--- FAIL: TestSeedVisibleFreeTextBodyKeyboardHasNoShowKey`
  - `seed_visible_test.go:309: the Title readout drew 10 asterisks; ...` frame
    `"qwertyuiopasdfghjklzxcvbnmABCspaceshownl**********10/18optionalTitle"`, the same for `Footer`, and `:314`
    show-key lines on every page of both
  - `--- FAIL: TestSeedVisibleFreeTextTitleAndFooterAreCleartextWithNoShowKey`
- **Ordering RED** (why §5.3 is in the same commit): §4 applied, §5.3 not, rc=1:
  `composer_hashlock_test.go:1205: the phrase screen drew 0 asterisks for 10 typed characters; the readout is not drawn (F-481). frame: "...abcspaceabcdefghij..."`.
- **GREEN** (the probe diff applied): the ten rows PASS; the whole gui package `bash /scratch/code/shibboleth/mnemonic-engrave/scripts/gui-shard-test.sh ./gui 24` (from the worktree root):
  `RESULT: ok -- all 1485 tests ran across 24 shards` (hashlock part, before the STOP-1 fold). After the STOP-1 fold
  (the three free-text rows added, `text_keyboard_test.go` changed, `freetext_proof.go` comment): ten plus three
  `TestSeedVisible*` rows PASS and `bash /scratch/code/shibboleth/mnemonic-engrave/scripts/gui-shard-test.sh ./gui 24` gives
  `RESULT: ok -- all 1488 tests ran across 24 shards`. Before the `text_keyboard_test.go` fold the same shard run
  failed exactly `TestTextKeyboardConstruction` (`page 0 function row: 5 keys, want 6`) and
  `TestNewlineLabelHasATapTarget` (`free-text function row is 251px, want the measured 328px`).
- **Mutants on GREEN** (rc=1 each; rows `^(TestSeedVisible.*|TestHashlockPhraseScreenDrawsTheReadout|TestHashlockPhraseScreenKeepsTheReadoutBudget)$`):
  - M-B, the phrase screen built with `NewAddressKeyboard` (cleartext, key kept): SV-SH-02 FAILs
    (`:64` per page; `:73 ... draws a "hide" key`); SV-SH-01, 03, 04 pass.
  - M-C, `Clear` back to `k.revealed = false` (key removed, readout masked): SV-SH-01, 03, 04 and
    `TestHashlockPhraseScreenDrawsTheReadout` FAIL (`drew 10 asterisks`, `drew 56 asterisks`).
  - M-D, `NewPassphraseKeyboard` made a seed keyboard (the change made global): SV-SH-P1..P6 all FAIL
    (`passphrase entry readout is not masked by default`, `BIP-39 passphrase readout is not masked by default`,
    `typed address: the reveal key does not read "hide"`, `NewPassphraseKeyboard: revealed = true, want false`).

## 7. Coverage map (rule -> rows)

| Rule | Rows |
|---|---|
| D1 cleartext from the first character, every length, on re-entry | SV-SH-01, SV-SH-03, SV-SH-04 (RED; M-C); `TestHashlockPhraseScreenDrawsTheReadout` (changed; F-481 mutation) |
| D2 no show/hide key on any page | SV-SH-02 (RED; M-B) |
| D3 passphrase keyboards unchanged | SV-SH-P1, SV-SH-P2, SV-SH-P6 (M-D); existing `passphrase_keyboard_test.go`, `passphrase_flow_test.go:399-445` |
| D4 public keyboards unchanged | SV-SH-P3, SV-SH-P4, SV-SH-P5, SV-SH-P6 (M-D); existing `text_keyboard_test.go` |
| D5 change local to the seed sites | SV-SH-P6 and M-D; `TestPassphraseKeyboardConstruction` (four function keys) unchanged |
| D7 free-text keyboards are seed keyboards | SV-SH-05, SV-SH-06, SV-SH-07 (RED on c311dcd); `TestTextKeyboardConstruction`, `TestNewlineLabelHasATapTarget` (changed); `TestGearIsOnTheTextKeyboardOnly`, `TestGearIsNotOnTheTitleOrFooterScreens` (newline and gear kept) |
| STOP-2 scope boundary | `TestComposerPreimagePlatePickIsMaskedAndNeverRevealsThePhrase` (unchanged, green) |
| Readout budget kept (F-481) | `TestHashlockPhraseScreenKeepsTheReadoutBudget` (message only), `TestHashlockPhraseLeadIsDrawnInsideTheBand` (unchanged, green) |
| D6 manual and spec | §9 T1, T2 (tk), S1, S2 (mnemonic-engrave); old texts each match once at the stated bases |

## 8. Gate (the repo's CI jobs, `.github/workflows/test.yml`; run once each to a file and grep it)

The builder runs on the GREEN head: `bash /scratch/code/shibboleth/mnemonic-engrave/scripts/gui-shard-test.sh ./gui 24`, run from the seedhammer worktree root, plus
`CGO_ENABLED=0 go test -timeout 20m` over every other package; `go test -tags oraclelive -run '^$' ./oracle/ ./gui/
./sysw/ ./cmd/emu/`; `./scripts/test-32bit.sh`; `GOOS=js GOARCH=wasm go vet ./cmd/emu/` and with `-tags
refugium`; `GOARCH=arm go vet ./md/` and `GOARCH=arm go build ./md/ ./gui/`; `./scripts/refugium-tagged-test.sh`;
both TinyGo builds with CI's flags and `./scripts/refugium-elf-check.sh default.elf refugium.elf`; `gofmt -l` on
the changed files (empty); and the two emulator walks, headless as `scripts/emu-refugium-walk.sh` does (build `cmd/emu` for wasm,
serve, drive with Playwright): `walk_hashlock_phrase.js` `run()` must return `ok: true`, and `shots_operator.js`
`run({ measure: true })` must report `planSteps: 45620139` (= `PLAN_STEPS`; dropped spaces move it, the `squash` check cannot see
them). The 18-shot capture itself needs the shot server and is not part of the gate. Baseline noise, not this FIX: `go vet ./gui/` reports the go1.25 `testing.ArtifactDir`
findings (mnemonic-engrave FOLLOWUPS `sh-host-vet-artifactdir-go125`), and `gofmt -l gui/` lists
`transaction.go`, `transaction_golden_test.go`, `transaction_txrecord_test.go` at c311dcd.

## 9. Lockstep and records

**Routing (coordinator 2026-12-09):** the toolkit manual texts T1, T2 go to a mnemonic-toolkit docs PR, and the
mnemonic-engrave spec texts S1, S2 and the journey edits J1-J3 go to a mnemonic-engrave docs PR, both opened by the build that lands this FIX.

**Toolkit manual** (mnemonic-toolkit, PR track there; base `origin/master` 3484cc22,
`docs/manual/src/40-cli-reference/43-ms.md`; each old text matches once at that base). The tk seed-visible FIX
(31ece3cf) carries `43-ms.md` T4/T5 and does not touch these lines. Free-text (STOP-1): a grep of
`docs/manual/src/40-cli-reference/43-ms.md` and `45-mr.md` for masked, `show`, `hide`, asterisk, reveal and
free text finds no sentence that promises a masked free-text readout, so there is no further tk text to change.

- **T1** `:521-522`, old: `the function row is page-cycle,` / `` `space`, `show` and backspace. ``
  new: `the function row is page-cycle,` / `` `space` and backspace. There is no `show` key: the phrase is a seed, ``
  / `and this screen always shows it as you type it.`
- **T2** `:640-641`, old: ``The keyboard's readout line above the keys is masked by default, one `*` per`` /
  ``character, and the `show` key toggles it to cleartext and back. Its height``
  new: `The keyboard's readout line above the keys shows the phrase as you type it,` /
  `in cleartext from the first character; nothing masks it. Its height`
  (the rest of the paragraph, the tail clamp and the `n/100` counter, is unchanged and still true).

**mnemonic-engrave spec** (PR track there; base `origin/HEAD` 5b8cc898, `design/SPEC_hashlock_H2_device.md` §4.2;
each old text matches once):

- **S1** `:204-205`, old: `The four-page printable-ASCII keyboard built with` / ``` `NewPassphraseKeyboard`
  (`gui/passphrase_keyboard.go:76`) — not `NewTextKeyboard` ```
  new: `The four-page printable-ASCII keyboard built with` / ``` `NewSeedKeyboard` (the `NewPassphraseKeyboard`
  grid without the reveal key; seedhammer `design/FIX_seed_visible.md`) — not `NewTextKeyboard` ```
- **S2** `:211-212`, old: `The keyboard's` / ``reveal (`show`) key is inherited as-is: secret-handling,
  non-gating (fidelity N-2).``
  new: `The phrase is a` / ``seed: the readout is cleartext from the first character and there is no reveal
  (`show`) key (Brian 2026-12-09; seedhammer `design/FIX_seed_visible.md`).``

- **J1** `design/journeys/build_pdf.py:478`: `shot('k08-typed.png','Text entry masks by default')` becomes
  `shot('k08-typed.png','Text entry shows what you type')`. **J2** `:479` (`shot('k09-revealed.png', ...'show' reveals it)`): delete
  the line. **J3** `design/journeys/capture_operator.py:42`: drop `"k09-revealed.png", ` from the expected shot list; rebuild
  `SeedHammer-II-operator-journey.pdf`. (Text only here; the capture and the PDF are the docs PR's to run.)

**WORDING_REVIEW rows** (mnemonic-toolkit `design/WORDING_REVIEW.md`, direct-pushed after the tk manual change
merges; status PROPOSED, author-decided under the 2026-12-09 ruling):

- **SVSH-W1** (43-ms.md `Hashlock phrase` screen, function-row sentence, T1): > "`space` and backspace. There is no `show` key: the phrase is a seed, and this screen always shows it as you type it."
- **SVSH-W2** (43-ms.md "The readout, and how much it shows", first sentence, T2): > "The keyboard's readout line above the keys shows the phrase as you type it, in cleartext from the first character; nothing masks it."
- **SVSH-W3** (mnemonic-engrave `design/journeys/build_pdf.py:478`, the k08 caption, J1; coordinator ruling 2026-12-09): > "Text entry shows what you type"

**mnemonic-engrave free-text spec** (`design/SPEC_seedhammer_engrave_free_text.md`, `design/SPEC_seedhammer_freetext_face_size_picker.md`,
`design/IMPLEMENTATION_PLAN_seedhammer_engrave_free_text.md`): a grep for masked, `show`, reveal and asterisk finds no
sentence promising a masked free-text readout. Two historical design sentences describe the pre-FIX construction of
the free-text variant (`SPEC_seedhammer_engrave_free_text.md:289` "so the reveal key keeps index 2", `:391` "the
reveal key still at index 2"); they record the design as built then, promise no masking, and are left as history
(the same rule as §4.3).

The device adds no text (§3). No CHANGELOG in this repo.

**FOLLOWUPS:** none. Both STOPs are ruled (§10), so the two input lines the first draft proposed are not filed.

## 10. Out of scope, and the two ruled STOPs

Out of scope: the `Keyboard`-type entries (already cleartext, §5.1); the passphrase keyboards (D3); tk CLI and GUI
seed reads (their own FIXes).

- **STOP-1 (ruled YES, coordinator 2026-12-09, provisional pending Brian):** the free-text plate keyboards are seed
  keyboards, because the free-text spec says a seed phrase is typed there (mnemonic-engrave
  `design/SPEC_seedhammer_engrave_free_text.md` §9). Folded as D7, §3 items 3-4, §4.1, §4.4, SV-SH-05..07.
- **STOP-2 (ruled NO CHANGE, coordinator 2026-12-09, provisional pending Brian):** the ruling covers what the user
  types. Screens that only display a phrase (the preimage-plate pick lead; the `Hash lock` confirm, `phrase: <n>
  characters`) stay as they are (scope boundary under §2).

## 11. How this was checked

(§6 rows for the hashlock keyboard were run by the first draft; the STOP-1 rows, the `text_keyboard_test.go` and
`freetext_proof.go` changes and the 1488-test shard run were added by the fold, 2026-12-09, Claude Sonnet 5.5
(claude-sonnet-5-5), on the same worktree. The full CI gate list of §8 is the builder's to run on the final head.)

Every RED, ordering, GREEN and mutant row in §6 was run on c311dcd in `/scratch/cache/fix-seed-visible-1209/sh`
(logs `/scratch/cache/fix-seed-visible-1209/red-c311dcd.log`, `green-gui.log`, `mutB.log`, `mutC.log`,
`mutD.log`). On the probe tree, rc=0 each (`gate.log`, `tinygo.log`): every non-gui package; oraclelive vet-build;
`test-32bit.sh`; both wasm vets; arm vet and build; `refugium-tagged-test.sh` (`1343 passed, 69 stepped aside for
the profile ... 0 FAIL of 1423`); both TinyGo builds (`-size short`, otherwise CI's flags) and
`refugium-elf-check.sh` (`RESULT: ok`).

Fold r1 (2026-12-09, Claude Sonnet 5.5, claude-sonnet-5-5; review `agent-reports/review-fixdoc-seed-visible-sh-1209.md`):
I1-I3, M1, N1-N4 folded. On the probe-applied tree (probe diff now includes `cmd/emu`): `walk_hashlock_phrase.js` `run()`
headless returned `ok: true`; `shots_operator.js` `run({ measure: true })` reported `planSteps: 45620139`;
`bash /scratch/code/shibboleth/mnemonic-engrave/scripts/gui-shard-test.sh ./gui 24` gave `RESULT: ok -- all 1488 tests ran across 24 shards`.
(That shard test needs `TMPDIR` set along with `GOTMPDIR`: with only `GOTMPDIR` set, `TestEngraveSinkCanKeepRawWords` fails its
spill-path check, a harness artifact.) The four §9 old texts were counted at their bases with a python
`str.count` (1 each). `git apply --check design/FIX_seed_visible-probe.diff` on c311dcd: clean.
