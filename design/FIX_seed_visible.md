# FIX: a typed seed is always visible on the device (hashlock phrase keyboard)

**Small track** (one Opus review round). Class: input (a holder who cannot see a seed they type makes mistakes; not a
secret fix). Author: Claude Opus 5.5 (claude-opus-5-5), 2026-12-09. Base: seedhammer `origin/main` c311dcd; anchors
are at that base unless stated. Location: `design/FIX_seed_visible.md` with the reference implementation
`design/FIX_seed_visible-probe.diff` (c311dcd to GREEN), as the fork's other FIX documents.

**Ruling (Brian 2026-12-09, verbatim):** "A user must be able to see a seed they type anywhere and everywhere.
Otherwise they will make a mistake." Coordinator rulings that bind this FIX (coordinator
`memory/seed-input-always-visible-1209.md`): Q1, the hashlock phrase counts as a seed; gui S3, a seed field has no
hide toggle; and the device ruling (coordinator 2026-12-09, provisional, on Brian's MORNING LIST): every on-device
keyboard that takes a seed shows its readout in cleartext from the first character and has no show/hide key;
passphrase keyboards are not changed (masked by default, with their `show` key). Why this FIX exists: coordinator
`agent-reports/review-fixdoc-seed-visible-tk-1209.md` I2 (no FIX owned the device site or the tk manual sentence
that promises it).

## 1. The defect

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
- **D5** The change is local to the seed site: `NewPassphraseKeyboard`, `NewAddressKeyboard`, `NewTextKeyboard`
  and `NewLineKeyboard` build exactly what they build today.
- **D6** The tk manual and the H2 spec say what the device does (§9).

Not decided here (§10, STOP-1 and STOP-2): the free-text plate keyboards, and the masked phrase on the
preimage-plate pick and confirm screens.

## 3. Holder-visible changes (complete list)

1. On the `Hashlock phrase` screen the readout above the keys shows the typed phrase, not asterisks.
2. On that screen the function row has three keys (page-cycle, `space`, backspace); the `show`/`hide` key is gone.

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
  sizing and positioning (`fr = append(fr[:2], fr[3])`), so the row is laid out without it. The three existing
  constructors pass `false`.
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
passphrase keyboards; unchanged (its masking rule is STOP-2). `freetext_proof.go:537-538` ("NewTextKeyboard starts
unrevealed") stays true under this FIX (STOP-1).

## 5. Tests

### 5.1 Sweep: every text-entry keyboard at c311dcd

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
| `freetext_flow.go:991` `ftTextEntryFlow` | `NewTextKeyboard` | free-text plate body | **undecided** | masked, `show` key | none: STOP-1 |
| `freetext_flow.go:1150` `ftLineEntryFlow` (Title, Footer) | `NewLineKeyboard` | free-text title/footer | **undecided** | masked, `show` key | none: STOP-1 |
| `gui.go:1086` `inputWordsFlow` (and every caller: seed, seedxor, derive_xpub, plate_verify, unlock_kdf) | `NewKeyboard(wordKeys)` | BIP-39 words | seed | cleartext, no mask path | unchanged |
| `sysw_load.go:119` (via `inputWordsFlow`, title `Passphrase`) | `NewKeyboard(wordKeys)` | sysw passphrase as words | passphrase | cleartext, no mask path | unchanged (D3 changes nothing) |
| `gui.go:1274` `inputCodex32Flow` (`newCodex32Keyboard`, `codex32_polish.go:264`) | `NewKeyboard(codex32Keys)` | ms1 / m*1 strings | seed | cleartext, no mask path | unchanged |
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
- Unchanged and still green (grep of `revealed`, `ppReveal`, `"show"`, `"hide"` and asterisk pins in gui tests):
  `passphrase_keyboard_test.go` (`NewPassphraseKeyboard` only: construction with four function keys and the reveal
  key at index 2, `Clear` resetting `revealed` to false, the toggle, the masked/revealed render, the key sizing),
  `text_keyboard_test.go` (`NewPassphraseKeyboard`, `NewAddressKeyboard`, the text keyboards; the 253 px passphrase
  function-row width), `passphrase_flow_test.go:399-445` and `:1347` (passphrase entry, masked and revealed),
  `passphrase_passproof_test.go:752` (`NewAddressKeyboard`). `freetext_proof.go:538` is a comment; unchanged
  (STOP-1).

## 6. RED and GREEN rows (go1.26.4 at `~/.local/go/bin`, `GOTOOLCHAIN=local CGO_ENABLED=0`, GOTMPDIR outside the worktree)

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
- **Ordering RED** (why §5.3 is in the same commit): §4 applied, §5.3 not, rc=1:
  `composer_hashlock_test.go:1205: the phrase screen drew 0 asterisks for 10 typed characters; the readout is not drawn (F-481). frame: "...abcspaceabcdefghij..."`.
- **GREEN** (the probe diff applied): the ten rows PASS; the whole gui package `gui-shard-test.sh ./gui/ 24`:
  `RESULT: ok -- all 1485 tests ran across 24 shards`.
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
| D5 change local to the seed site | SV-SH-P6 and M-D; `TestPassphraseKeyboardConstruction` (four function keys) unchanged |
| Readout budget kept (F-481) | `TestHashlockPhraseScreenKeepsTheReadoutBudget` (message only), `TestHashlockPhraseLeadIsDrawnInsideTheBand` (unchanged, green) |
| D6 manual and spec | §9 T1, T2 (tk), S1, S2 (mnemonic-engrave); old texts each match once at the stated bases |

## 8. Gate (the repo's CI jobs, `.github/workflows/test.yml`; run once each to a file and grep it)

The builder runs on the GREEN head: `mnemonic-engrave/scripts/gui-shard-test.sh ./gui/ 24` plus
`CGO_ENABLED=0 go test -timeout 20m` over every other package; `go test -tags oraclelive -run '^$' ./oracle/ ./gui/
./sysw/ ./cmd/emu/`; `./scripts/test-32bit.sh`; `GOOS=js GOARCH=wasm go vet ./cmd/emu/` and with `-tags
refugium`; `GOARCH=arm go vet ./md/` and `GOARCH=arm go build ./md/ ./gui/`; `./scripts/refugium-tagged-test.sh`;
both TinyGo builds with CI's flags and `./scripts/refugium-elf-check.sh default.elf refugium.elf`; `gofmt -l` on
the changed files (empty). Baseline noise, not this FIX: `go vet ./gui/` reports the go1.25 `testing.ArtifactDir`
findings (mnemonic-engrave FOLLOWUPS `sh-host-vet-artifactdir-go125`), and `gofmt -l gui/` lists
`transaction.go`, `transaction_golden_test.go`, `transaction_txrecord_test.go` at c311dcd.

## 9. Lockstep and records

**Toolkit manual** (mnemonic-toolkit, PR track there; base `origin/master` 3484cc22,
`docs/manual/src/40-cli-reference/43-ms.md`; each old text matches once). The coordinator routes it (the tk
seed-visible FIX carries `43-ms.md` T4/T5 and names these lines out of its scope).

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

**WORDING_REVIEW rows** (mnemonic-toolkit `design/WORDING_REVIEW.md`, direct-pushed after the tk manual change
merges; status PROPOSED, author-decided under the 2026-12-09 ruling):

- **SVSH-W1** (43-ms.md `Hashlock phrase` screen, function-row sentence, T1): > "`space` and backspace. There is no `show` key: the phrase is a seed, and this screen always shows it as you type it."
- **SVSH-W2** (43-ms.md "The readout, and how much it shows", first sentence, T2): > "The keyboard's readout line above the keys shows the phrase as you type it, in cleartext from the first character; nothing masks it."

The device adds no text (§3). No CHANGELOG in this repo.

**FOLLOWUPS** (mnemonic-engrave `design/FOLLOWUPS.md`, the fork's list; direct-pushed after this FIX's PR merges,
listed verbatim in the author report): one line per open STOP (§10).

## 10. Out of scope, and the two STOPs

Out of scope: the `Keyboard`-type entries (already cleartext, §5.1); the passphrase keyboards (D3); tk CLI and GUI
seed reads (their own FIXes).

- **STOP-1 (product, undecided):** the free-text plate keyboards, `freetext_flow.go:991` (`NewTextKeyboard`, the
  plate body) and `:1150` (`NewLineKeyboard`, Title and Footer), are masked by default with a `show` key. They take
  arbitrary text, not a named seed; but the free-text spec says "A free-text box is where someone will type a seed
  phrase" (mnemonic-engrave `design/SPEC_seedhammer_engrave_free_text.md` §9). The brief's three classes (seed,
  passphrase, public) do not decide them. Options: (a) unchanged, pinned masked; (b) a seed keyboard (cleartext, no
  key), which also changes `freetext_proof.go:537-538` and the free-text tests that read the readout. Not chosen
  here; no pin is written for them.
- **STOP-2 (product, undecided):** after the phrase is typed, the preimage-plate pick lead and the `Hash lock`
  confirm print `phrase: <n> characters` and never the phrase (mnemonic-engrave `SPEC_hashlock_H6_preimage_plates.md`
  §5.3 item 7; `composer_preimage_plate.go:141-151`). Those are displays, not keyboards, so the device ruling does
  not reach them; whether "see a seed they type anywhere and everywhere" does is the coordinator's call. Unchanged
  here.

## 11. How this was checked

Every RED, ordering, GREEN and mutant row in §6 was run on c311dcd in `/scratch/cache/fix-seed-visible-1209/sh`
(logs `/scratch/cache/fix-seed-visible-1209/red-c311dcd.log`, `green-gui.log`, `mutB.log`, `mutC.log`,
`mutD.log`). On the probe tree, rc=0 each (`gate.log`, `tinygo.log`): every non-gui package; oraclelive vet-build;
`test-32bit.sh`; both wasm vets; arm vet and build; `refugium-tagged-test.sh` (`1343 passed, 69 stepped aside for
the profile ... 0 FAIL of 1423`); both TinyGo builds (`-size short`, otherwise CI's flags) and
`refugium-elf-check.sh` (`RESULT: ok`). The four §9 old texts were counted at their bases with a python
`str.count` (1 each). `git apply --check design/FIX_seed_visible-probe.diff` on c311dcd: clean.
