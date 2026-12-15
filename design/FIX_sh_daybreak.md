# FIX: Daybreak seedhammer fixes SH-01..SH-08 plus S3a (sh-D)

**Small-fix track.** Review class **B by override** (see §7). Grades: 0 C / 0 I / 6 M / 2 N (SH-01..08); S3a closes one
secret-handling N.
Source (decided, not re-ruled here): coordinator `agent-reports/grade-daybreak-sh-1214.md` (base, grade table, named change
S3a, text ruling T2, rulings Q1-Q3, order O1, PR plan row 2). Brian 2026-12-14: SH-08 gets **no page jump** (coordinator
memory `daybreak-sh08-no-page-jump-1214`); the filed N `sh-plate-list-744-paging-ux` closes wontfix after merge, citing that ruling.
Author: Claude Opus 5.5 (claude-opus-5-5), 2026-12-14. Base: seedhammer `origin/main`
8b0b77241783229fde650e0b98b0b42251517a44. All line anchors are at that base.
Branch: `fix/daybreak-sh`. Go: 1.26.x (gui tests call `t.ArtifactDir`; the measurements below used go 1.26.8).

## 1. What lands

1. **The Daybreak patch, applied as is.** The patch file is the integration layer `sh.patch`, sha256
   `e450344ab5f028d1cff57195b316111b5f16f0cf6b2331b0451be9bff83e6921` (byte-identical to the evidence `fixes.patch`).
   It applies to 8b0b7724 with `git apply` with no fuzz (rc 0): 17 files, 329 insertions, 77 deletions. The builder
   applies the file as given and edits none of its hunks. The coordinator hands the builder the file; its path is
   outside this repo.
2. **S3a** (§3), on top of the patch, in `bip39/bip39.go` and `bip39/fix_sh_bip39_admission_test.go`.

Nothing else changes. No new device text, flag, exit code, type or command.

## 2. Per id: what changes and why

- **SH-01 (Minor, class C).** `bc/urtypes/urtypes.go` `parseKeypath` (:417): a numeric child index and both ends of a range
  are refused at `>= hdkeychain.HardenedKeyStart` (2^31) instead of `> math.MaxUint32` (:427, :443); the `math` import
  goes. Why: BCR-2020-007 carries the hardened flag separately, so an index of 2^31 or more aliased into the hardened half
  or wrapped. Test: `TestBughuntSh236HDKeyIndexAtLeast2p31` (`bc/urtypes/bughunt_sh2_s3_test.go`) loses its
  `t.Skip("deferred-minor: sh-ur-hdkey-index-range")`, pins the four boundary origins to exact paths and the upper valid
  children, and adds two refusal cases (`children 2^31 hardened`, `children range starting at 2^31`). No code outside
  `bc/` imports `bc/urtypes` today, so no holder path reaches it.
- **SH-02 (Nit, class C +A).** `bip32/bip32.go` `ParsePathElement` (:69): the suffix is stripped into a new local
  `digits`, so both error texts quote the element as typed. Text ruling T2: the templates
  `bip32: invalid path element: %q` and `bip32: path element out of range: %q` are unchanged; `%q` now holds the input
  with its `h` or `'`. Reach: biptool stderr (exit 2 unchanged) and library errors; device screens show fixed texts. No
  WORDING row. The patch's hunk in `design/FIX_sh_bip32_unhardened.md` updates §2 R1/R2 to match.
- **SH-03 (Minor, class B by override).** `bip39/bip39.go`: new `englishWordLetters` (ASCII letters only, non-empty).
  `Parse` and `ParseMnemonic` call it on each token before uppercasing; a token that fails is an unknown word at its
  1-based position, after `clear(m)`. Why: `ToUpper` maps U+017F (long s) to `S` and U+0131 (dotless i) to `I`, so
  `sauſage` and `wınner` were admitted as `sausage` and `winner`. Scope ruling Q3 (a): every caller. Passphrases are not
  touched. It fails closed: such a record now classifies as unknown, which neither section admits.
- **SH-04 (Minor, class D, test only).** `gui/unlock_platelist_test.go` `TestPlateLabelFitsThePanel` builds real
  `seal.AdmittedRecord`s, checks `plateLabel` output, and measures each label plus its `(sealed) (cut)` form at natural
  width and at panel width (a second line fails it). Why: the old test measured string literals.
- **SH-05 (Minor, class D, test only).** `seal/container_test.go` `TestCountCapIsAboveAnyByteLegalPayload` pins
  `MaxRecords == 1024` (ruling Q1 (a): a host/device wire contract, me `MAX_RECORDS` = 1024).
- **SH-06 (Nit, class D, test only).** The same test derives the 16-byte minimum from `codex32.AssembleMD1(nil)` and
  checks the 17-byte mk1 minimum, instead of the literal 16.
- **SH-07 (Minor, class D, CI change).** `gui/bip85_test.go` builds the above-limit indices through
  `aboveBIP85IndexLimit()` (empty where `int` is 32 bits); `gui/singlesig_restore_test.go` and
  `gui/multisig_restore_test.go` drop the unused `hdkeychain` guards. The workflow gains the ARM GUI test-compile step
  (§5). Why: the gui tests did not compile for a 32-bit target, so CI skipped them there.
  `sh-test-32bit-bip32` stays open (`scripts/test-32bit.sh` is untouched). The FOLLOWUPS line's recorded fix was `GOARCH=arm go vet ./md/ ./gui/`; this doc compiles the tests with `go test -c` instead, because `CGO_ENABLED=0 GOARCH=arm go vet ./gui/` fails on the fixed tree for an unrelated reason (`testing.ArtifactDir requires go1.26 or later (file is go1.25)` in two golden tests).
- **SH-08 (Minor, class B by override).** `gui/unlock_platelist.go` `unlockPlateListFlow` (:75): labels are kept for the
  current page only (`labelFor(i)` builds one on demand; the cache is cleared after every engrave and at the page
  button); the engrave title is `labelFor(sel)`; `entries` and `body` no longer size from the label slice. The screen is
  byte-identical. New `gui/unlock_whole_test.go` `TestPlateListWholeLargePayload` walks 372 + 372 records over every
  page and the wrap, and checks the wrapped selection's bytes and title. New `seal/full_sections_test.go`
  `TestFullSectionsInspectUnlockAndWipe` opens 372 + 372 records and checks the wipe. **No page jump** (Brian
  2026-12-14). The device peak heap (`sh-seal-open-heap-device-measure`) stays open and does not gate this PR.

## 3. S3a (named change, exact text)

In `bip39.ParseMnemonic` (base bip39/bip39.go:443-462; after the patch :460-482), after the patch is applied:

- The existing unknown-word exit (base :452-454; after the patch :473-475) becomes: `clear(m)`, then
  `return nil, fmt.Errorf("bip39: unknown word at position %d", i+1)`. The old text `bip39: unknown word: %q` goes.
- The `ErrInvalidChecksum` exit (base :457-459; after the patch :478-480) calls `clear(m)` before `return nil, ErrInvalidChecksum`.
- The patch's new non-ASCII exit already does both; after S3a every error exit of the loop and the checksum exit gives
  one text per refusal and clears `m`. The word-count exit returns before `m` exists and is unchanged.

Why: architect ruling H5 chose position-only text for this function (Parse already complies), and a Go-string copy of a
word cannot be wiped. Holder reach: none on the device (gui/derive_xpub.go:321-323 and gui/gui.go:2969 drop the error;
sysw/classify.go:127 uses a bool); only the dev tools `cmd/buildpayloadcards` and `cmd/buildpayloadcomposer` print it.
`git grep 'unknown word'` over `*.go` at base: no test pins the old ParseMnemonic text.

New test, in `bip39/fix_sh_bip39_admission_test.go` directly after `TestParseUnknownWordErrorCarriesPositionNotWord`
(:284): **`TestParseMnemonicUnknownWordErrorCarriesPositionNotWord`**. Two cases, each `ParseMnemonic(input)` must
return an error whose text equals `want` and does not contain the word:
- eleven `zoo` then `notaword`: want `bip39: unknown word at position 12`;
- `qqqzzz` then eleven `zoo`: want `bip39: unknown word at position 1`.
On failure it prints `ParseMnemonic(%q) error %v; want %q`.

The `clear(m)` half of S3a has no RED row: `ParseMnemonic` has no accumulator seam (Parse has `parseWordsHook`), and the
grade names only the text row.

## 4. RED rows

R = 8b0b7724 plus the patch's `_test.go` hunks plus the §3 test, no production change. "Plant" rows show a test-only
change detects a fault that the old test misses: the plant goes into production code on R (new test) and on clean
8b0b7724 (old test). Run from the repo root with go 1.26.

| # | id | test (file) | state | command | expected on that state |
|---|---|---|---|---|---|
| 1 | SH-01 | `TestBughuntSh236HDKeyIndexAtLeast2p31` (bc/urtypes/bughunt_sh2_s3_test.go) | R | `go test -count=1 ./bc/urtypes` | rc 1; 7 subtests FAIL with `accepted:`: `origin_2^31_unhardened` (`origin path /0h`), `origin_2^31_hardened` (`/0`), `origin_2^32-1_hardened` (`/2147483647`), `children_2^31`, `children_2^31_hardened`, `children_range_starting_at_2^31`, `children_range_ending_at_2^31` |
| 2 | SH-02 | `TestFixShBip32UnhardenedPathElementOutOfRangeText`, `TestInvalidPathElementKeepsHardenedMarker` (bip32/fix_sh_bip32_unhardened_test.go) | R | `go test -count=1 ./bip32` | rc 1; `ParsePathElement("2147483648h") error = bip32: path element out of range: "2147483648"` (same for `'`); `ParsePathElement("xh") error = bip32: invalid path element: "x"` (and `x'`; `h` and `'` give `""`) |
| 3 | SH-02 | `TestFixShBip32UnhardenedBiptoolPath` (cmd/biptool/fix_sh_bip32_unhardened_test.go) | R | `go test -count=1 ./cmd/biptool` | rc 1; two lines `exit 2 stdout "" stderr "biptool: bip32: path element out of range: \"2147483648\"\n"; want ... \"2147483648h\"` (and `'`) |
| 4 | SH-03 | `TestEnglishMnemonicRequiresASCIILetters` (bip39/bip39_test.go) | R | `go test -count=1 ./bip39` | rc 1; subtests `Parse` and `ParseMnemonic` each FAIL `accepted non-ASCII letters in sausage` |
| 5 | S3a | `TestParseMnemonicUnknownWordErrorCarriesPositionNotWord` (bip39/fix_sh_bip39_admission_test.go) | R | same run as row 4 | `ParseMnemonic("zoo ... zoo notaword") error bip39: unknown word: "notaword"; want "bip39: unknown word at position 12"` and the `qqqzzz` line with `position 1` |
| 6 | SH-04 | `TestPlateLabelFitsThePanel` (gui/unlock_platelist_test.go) | R + plant: gui/unlock_plates.go:53 `" (sealed)"` -> `" (sealed, second section engraved apart)"` | `go test -count=1 -run '^TestPlateLabelFitsThePanel$' ./gui` | rc 1; 5 lines, e.g. `label "md1 481/481 \| 64/64 (sealed, second section engraved apart) (cut)" needs (530,23), got (430,41) at width 464`. Same plant on 8b0b7724 (old test): rc 0, PASS |
| 7 | SH-05 | `TestCountCapIsAboveAnyByteLegalPayload` (seal/container_test.go) | R + plant: seal/wire.go:60 `MaxRecords = 1000` | `go test -count=1 -run '^TestCountCapIsAboveAnyByteLegalPayload$' ./seal` | rc 1; `MaxRecords = 1000, want 1024`. Same plant on 8b0b7724: rc 0 |
| 8 | SH-06 | same test | R + plant: first statement of `codex32.ValidMD` (codex32/mdmk.go:137) `if len(s) < 17 { return false }` | same command | rc 1; `expected a 16-byte classifiable md1, got "md1t7yjcvgk6xetg"`. Same plant on 8b0b7724: rc 0 |
| 9 | SH-07 | (compile) | clean 8b0b7724 | `CGO_ENABLED=0 GOARCH=arm go test -c -o "$(mktemp -d)/gui-arm.test" ./gui/` | rc 1; 6 `(overflows)` errors: singlesig_restore_test.go:179, bip85_test.go:309, :310, :382 (twice), multisig_restore_test.go:68 |
| 10 | SH-08 | `TestPlateListWholeLargePayload` (gui/unlock_whole_test.go) | R | `go test -count=1 -v -run '^TestPlateListWholeLargePayload$' ./gui` | **no RED** (perf change; the old code is functionally right): rc 0, `744 plates, 107 pages and wrap`, total allocated 59,204,896 bytes (amd64) |
| 11 | SH-08 | `TestPlateListMarksCutAfterACompletedEngraveAndNotAfterACancelledOne` (gui/unlock_plates_test.go, unchanged) | GREEN + plant: delete the two lines `clear(labels)` / `labels = labels[:0]` after the engrave in `unlockPlateListFlow` | `go test -count=1 -run '^TestPlateListMarksCutAfterACompletedEngraveAndNotAfterACancelledOne$' ./gui` | rc 1; `a COMPLETED engrave did not mark the plate as cut` (the page cache invalidation is guarded) |

GREEN (R plus the patch's production hunks plus S3a): rows 1-5 `go test -count=1 ./bc/urtypes ./bip32 ./bip39
./cmd/biptool ./seal ./sysw` rc 0 (6 `ok`); rows 6-8 unplanted are part of the gate; row 9 rc 0; row 10 rc 0 with
52,160,424 bytes (about 12% less).

## 5. Tests that change, and the CI change

Changed: `bc/urtypes/bughunt_sh2_s3_test.go`, `bip32/fix_sh_bip32_unhardened_test.go`, `bip39/bip39_test.go` (new
`TestEnglishMnemonicRequiresASCIILetters`; new case `non-ASCII word after eleven good ones` in
`TestParseZeroesItsAccumulatorOnEveryErrorExit`), `bip39/fix_sh_bip39_admission_test.go` (S3a test),
`cmd/biptool/fix_sh_bip32_unhardened_test.go`, `gui/bip85_test.go`, `gui/multisig_restore_test.go`,
`gui/singlesig_restore_test.go`, `gui/unlock_platelist_test.go`, `seal/container_test.go`. New: `gui/unlock_whole_test.go`,
`seal/full_sections_test.go`. No test is deleted.

`.github/workflows/test.yml` (job `tests`, the 32-bit block before `GOARCH=arm go vet ./md/`), verbatim from the patch:
the comment's last three lines `device-side packages built for a 32-bit target on every run. (gui's` / `tests are not
vetted here: gui/singlesig_restore_test.go already` / `overflows a 32-bit int.)` become `device-side packages built for
a 32-bit target on every run. Compile the GUI tests as well so` / `boundary fixtures continue to fit native 32-bit ints.`,
and a new step follows the comment:
`- run: CGO_ENABLED=0 GOARCH=arm go test -c -o "$RUNNER_TEMP/gui-arm.test" ./gui/`.
Not covered: the step does not compile the `-tags refugium` gui tests for a 32-bit target (they compile today: rc 0 with `-tags refugium`, measured 2026-12-14).
The PR description says: "changes `.github/workflows/test.yml`: adds an ARM GUI test-compile step".

## 6. Gate

Local, on the GREEN head, each run once to a file and grepped (measured 2026-12-14 on the scratch GREEN, go 1.26.8):
- `/scratch/code/shibboleth/mnemonic-engrave/scripts/gui-shard-test.sh ./gui 24`, run from the fork worktree root (the script takes the package relative to the cwd): rc 0, `partition verified exhaustive: 1489 == 1489`,
  `RESULT: ok -- all 1489 tests ran across 24 shards`.
- `scripts/refugium-tagged-test.sh`: rc 0, `RESULT: ok -- 1347 passed, 69 stepped aside for the profile and 2 for the
  environment, 9 deferred-minor, of 1427 tests under -tags refugium`.
- `scripts/test-32bit.sh`: rc 0 (`GOARCH=386 test:  exit 0`, `GOARCH=arm build: exit 0`).
- Also run: the non-gui packages `CGO_ENABLED=0 go test -count=1 -timeout 20m $(go list ./... | grep -v '/gui$')`: rc 0,
  62 `ok`, 0 FAIL; and row 9's command, as printed: rc 0.

CI on the exact head (coordinator ruling 2026-12-14): `gh workflow run test.yml --repo bg002h/seedhammer --ref fix/daybreak-sh` and
`gh workflow run image.yml --repo bg002h/seedhammer --ref fix/daybreak-sh`, each run's head sha equal to the PR head, every job green (as for
PR #29). `scripts/push-via-staging.sh` is not used: a staging push draws only `Build image` (on `create`), so `Test`, the job that holds the
new ARM step, would never run on the head (FOLLOWUPS `sh-typerule-r3-n2-workflow-skips-pr-branches`).
Check each run (`gh workflow run` prints no run id, and `image.yml` already has a `create`-event run on the branch):
`gh run list --repo bg002h/seedhammer --branch fix/daybreak-sh --workflow test.yml --event workflow_dispatch --json databaseId,headSha,conclusion,status --limit 1`
and the same with `--workflow image.yml`; each `headSha` = the PR head and `conclusion` = `success`.

No mutation gate (Go repo); the whole-diff review keeps both slices.

## 7. Review class

`review-class.sh` has no Go paths, so it computes D ("no production code changed") for every fork file. Override,
per file: **B** `bip39/bip39.go` (seed-word admission), `gui/unlock_platelist.go` (picks the record sent to the
engraver); **C** `bc/urtypes/urtypes.go`, `bip32/bip32.go` (+A: error text); **D** the tests, `.github/workflows/test.yml`,
`design/FIX_sh_bip32_unhardened.md`, this doc. PR class **B**: an s1 Opus design/threat slice with executed probes
(repeat the grade's host-seal probe for SH-03), then an s2 Sonnet tests-can-fail slice.

## 8. Landing and order

- Squash merge, with `Signed-off-by: bg002h <bg002h@users.noreply.github.com>`.
- O1: sh-D may merge before the me PR, but mnemonic-engrave's re-pin of `third_party/seedhammer` to the sh-D merge waits
  for ME-SH03, and no firmware build containing sh-D ships before a me release containing ME-SH03.
- No toolkit manual lockstep (no mr or md-cli flag or text changes).

**Not in this FIX:** ME-SH03 (`me seal` refuses a non-ASCII mnemonic record) is the mnemonic-engrave PR's, per O1. The
SH-08 page jump (Brian: none). The RP2350 peak-heap measure.

## 9. FOLLOWUPS (listed only; they go to mnemonic-engrave `design/FOLLOWUPS.md` by direct push, never in this PR)

New, with its secret-criticals row (from the grade):

    - [sh-bip39-parsemnemonic-error-exits-unwiped] status=open grade=N kind=secret owner=sh-daybreak filed=2026-12-14 src=coordinator/agent-reports/grade-daybreak-sh-1214.md#named-changes refs=sh-bip39-unknown-word-error-copy repo=seedhammer :: bip39.ParseMnemonic returns on an unknown word (bip39.go:453) and on ErrInvalidChecksum (:458) without clear(m), unlike Parse's every-error-exit rule; the input is already a Go string, so the extra exposure is the word-index copy; closes with S3a.

Closure lines after the merge (one `closed@<merge-sha>` line per id, same keys (the two legacy heading-format ids `sh-ur-hdkey-index-range`, grade M kind input, and `sh-gui-test-32bit-int-overflow`, grade M kind test, are converted to the line format when closed), text ending
`(2026-..: Daybreak SH-0n, sh-D)`): `sh-ur-hdkey-index-range`, `sh-urtypes-keypath-unhardened-wrap` (SH-01);
`sh-bip32-err-drops-marker` (SH-02); `sh-bip39-parse-nonascii-casefold` (SH-03);
`sh-bip39-parsemnemonic-error-exits-unwiped` (S3a); `sh-platelabel-test-measures-literals`,
`sh-platelist-test-comment-digits` (SH-04); `sh-maxrecords-value-pin` (SH-05); `sh-cap-test-16-literal` (SH-06);
`sh-gui-test-32bit-int-overflow` (SH-07); `sh-unlock-platelist-frame-alloc` (SH-08). Secret-criticals row 421
`sh-bip39-unknown-word-error-copy` closes with S3a. Stay open: `sh-bip32-path-sign-prefix`, `sh-test-32bit-bip32`,
`sh-seal-open-heap-device-measure`, the UR siblings `sh-ur-range-shape`,
`sh-ur-script-type-mismatch`, `sh-ur-hdkey-depth-noop`. `sh-plate-list-744-paging-ux` closes `status=wontfix@brian-2026-12-14-no-page-jump` (Brian 2026-12-14: no page jump).
