# md/testdata/vectors — vendored md-codec golden vectors

> **This fork is not version 1 yet.** The fork has not reached v1 and has not been
> formally released. Backward compatibility and availability are not guaranteed.

These are byte-exact cross-language golden vectors for the md1 encoder,
copied verbatim from the constellation source of truth:

- Source crate: `descriptor-mnemonic/crates/md-codec`
- Commit: `5a0a4f41` (md-codec v0.42.0, tag `md-cli-v0.13.0`)
- Path: `tests/vectors/<name>.{bytes.hex,phrase.txt,descriptor.json}`

Each vector has three files:

- `<name>.bytes.hex` — the exact `encode_payload` byte output (hex), the
  PRIMARY byte-parity gate for `encodePayload`.
- `<name>.phrase.txt` — the full md1 string. For single-string vectors this
  is the `encode_md1_string` output (the `encodeMD1String == .phrase.txt`
  gate). For the force-chunked vector (`wsh_multi_chunked`) it is a
  multi-chunk-format string prefixed with a `chunk-set-id:` header line, so
  it is EXCLUDED from the single-string parity table (R0-M3).
- `<name>.descriptor.json` — the AST used to build the Go `descriptor` input.

The original 10-entry MANIFEST (md-codec `src/test_vectors.rs`), including the
force-chunked `wsh_multi_chunked`, is vendored here. `chunked_md1_vector` (the
≥4-chunk 6-key wsh-sortedmulti from `me-cli/src/bundle.rs:547-585`) is NOT a
copyable file — it is hand-built in `chunk_test.go`.

Re-pinned 2026-08-14 (S0 D8, 0.36.0 → 0.42.0): all 30 files across these 10
vectors are byte-identical between the two commits — `cmp` confirms zero
drift in `.bytes.hex`, `.descriptor.json`, and `.phrase.txt` for every
vector. As of the new commit, `MANIFEST` in the primary is a canonical
**15-entry** corpus: the original 10 plus five Part-3 additions.

**All five additions are now vendored and exercised.** D8 is
a *coverage* catch-up — the plan's own words are that the vendored set was "an
older, **smaller** sample, and a gate accepting them would prove agreement with
a subset of ourselves" — so re-pinning the provenance strings while leaving the
new vectors out would have delivered none of it. Note that
`md/testdata_test.go` enumerates vectors from a **hand-maintained list**, not a
directory scan, so copying files in without adding their names is a silent
no-op. Compare that list against the primary's `MANIFEST` on every re-pin.

| vector | state |
| --- | --- |
| `tr_with_leaf`, `nums_taproot`, `single_string_boundary` | exercised, single-string + byte parity |
| `wsh_sortedmulti_2chunk` | exercised, byte parity only — its `.phrase.txt` is a 3-line chunk-format string with a `chunk-set-id:` header, like `wsh_multi_chunked` |
| `sh_wpkh` | exercised, single-string + byte parity. Its pathless origin decodes by md-codec's `canonical_origin` entry for `sh(wpkh(@N))`, m/49'/0'/0'. A pathless card of a shape with no entry is still refused (F-166); `md/bip49_test.go` holds the table to md-cli 0.25.0's cards. |

## Keyed conformance vectors (R3, vendored 2026-08-20)

- Source: `descriptor-mnemonic` `b3b10f09`, `crates/md-codec/tests/vectors/`
- Names: `keyed_*` — 12 vectors, 5 files each including `.conformance.json`
  (`keyed_tr_sortedmulti_a` added 2026-08-20 with R5, from `75032c2f`;
  `keyed_tr_depth2_rightspine` added the same day from `b8663056` — the
  mirror of the left-heavy depth-2 tree, without which a tree-rebuilder
  mutation that ignores leaf depth passes)

These carry REAL xpubs (BIP-39's published "abandon … about" mnemonic at
`bip48-p2wsh` accounts 0..3, master fingerprint `73c5da0a` — never put funds
behind them), which is what the other 15 vectors could not do: every entry in
the primary's MANIFEST was keyless, so this port could agree with Rust about
every byte on the wire and still compute a different KEY-DEPENDENT identity.

`<name>.conformance.json` carries the template, path, keys, fingerprints,
`md1_encoding_id`, BOTH wallet ids, and per chain the canonical descriptor
string plus three addresses. `md/conformance_keyed_test.go` is the gate.

It found F-212 on its first run: Go and Rust compute different
`WalletPolicyId`s when the origin is ELIDED, and agree when it is explicit.
That gap is pinned by shape in the test, not skipped.

### REGENERATED 2026-08-20 with per-key origins (F-217)

Every multi-key keyed vector previously declared **one** key origin for
**several different** keys — `[73c5da0a/48'/0'/0'/2']` bound to two, three or
four distinct xpubs. BIP-32 is deterministic, so that pair names exactly one
key: the vectors pinned a wallet that cannot exist. Measured before the fix:
**9 contradictory, 0 consistent**; after: **0 and 11**.

Cause was `md encode --path`, which flattens per-key ("Divergent") origins to a
single shared one. The keys are genuinely accounts 0..3 of BIP-39's test seed,
so each now declares its TRUE origin `48'/0'/N'/2'` — written in the TEMPLATE
(`@0/48'/0'/0'/2'/<0;1>/*`), which is where md has always taken per-key origins,
and `path` is dropped on exactly those vectors because `--path` would flatten
back what the template just said.

Nothing here caught it, and nothing could have: addresses derive from the xpubs
a card CARRIES, never from the origin it declares, so every address in every
vector matched either way. `descriptor-mnemonic` `fe4b1ec9` adds the encoder
refusal and a corpus gate; the Go port needs no change to AGREE, since the wire
bytes and every identity moved together.

### `keyless_tr_with_leaf` (Stage 4, added 2026-08-20)

The same template as `keyed_tr_with_leaf` with **no keys**, so it lands on the
device's `expandUnsupported` branch carrying nothing an address could be derived
from. `gui/policy_address_test.go` uses it as the NEGATIVE case: the addresses
affordance must not be drawn, and the "display only" refusal must survive.

Without it that suite could pass while offering the addresses button to every
policy — including ones no address exists for.

Regenerate (`descriptor-mnemonic` at or after `bf028ad0`):

```sh
md encode "$(cat md/testdata/vectors/keyed_tr_with_leaf.template)" \
   --path "48'/0'/0'/2'" --force-chunked | grep '^md1' \
   > md/testdata/vectors/keyless_tr_with_leaf.phrase.txt
```

`--path` is required: the `tr()` wrapper has no canonical default origin, so
without it the card only PARTIAL-decodes. It carries no `.conformance.json` —
there are no addresses to conform to, which is the entire point of it.

### `keyed_tr_multi_a` (Stage 4, added 2026-08-20)

From `descriptor-mnemonic` `97d39e4b`, where it was added FIRST per the
Rust-primary rule. It is the corpus's only order-SENSITIVE tap leaf: every other
multi-key leaf is `sortedmulti_a`, which sorts on the derived keys and therefore
reads the same in any order, so "preserve the WRITTEN key order" was asserted by
nothing. A mutation reversing a leaf's key indices passed the whole suite.

It discriminates, and that was checked rather than assumed — `multi_a` and
`sortedmulti_a` over the SAME two keys give different addresses
(`bc1pf4auj…` vs `bc1p588jm…`). Had they matched, the written order would already
have been sorted order.

### `gap_tr_leaf_and_v` (Stage 4, added 2026-08-20)

`tr(@0/<0;1>/*,and_v(v:pk(@1/<0;1>/*),older(144)))` — a timelocked taproot leaf.
**A capability gap, vendored deliberately.** The card encodes, and the PRIMARY
derives its addresses; this port's tap-leaf emitter describes pk / multi_a /
sortedmulti_a only, so it refuses. `gui/policy_address_test.go` asserts the
refusal, which is what covers `complexAddressSource`'s derive probe — every
conformance vector derives, so deleting the probe broke nothing without this.

Rust's addresses are stored in its `.conformance.json` so that a future emitter
fix has ground truth. It is named `gap_*` rather than `keyed_*` on purpose: it is
NOT a conformance vector, and must not be swept into
`md/conformance_keyed_test.go`'s glob, which expects identities it has no reason
to carry. Pinned by shape — when the emitter grows `and_v`/`older` leaves the
test FAILS saying the gap is closed, rather than going quiet.

**Status 2026-09-02: CLOSED.** The paragraph above describes the gap as it was
filed. F-214's emitter grew `and_v`/`older` leaves, the pinned test failed with
"THE GAP IS CLOSED", the derived address matched the vendored one byte for byte,
and the test is now the positive `TestTheTimelockedTapLeafGapIsCLOSED`
(`gui/policy_address_test.go`). The vector stays, as the only timelocked tap leaf
in this repo.

## The compose corpus (wallet-policy composer, Stage 2)

The 26 `compose_*` / `keyed_compose_*` vectors are the Rust primary's
`MANIFEST` entries for the composer (descriptor-mnemonic
`crates/md-codec/tests/compose_support.rs::family()`), vendored by
`scripts/vendor-compose-vectors.sh` and pinned in
`compose_vectors.provenance.json` (checked by `md/compose_vectors_pin_test.go`).
They are all FORCE-CHUNKED, so they are deliberately absent from
`singleStringVectorNames`/`byteParityVectorNames`; their byte and chunk parity
is asserted by `md/compose_test.go` against the BUILDER (`md.Compose`), not
against a hand-loaded descriptor. Two further `family()` entries
(`compose_wsh_keyless_hash_path`, `compose_wsh_keyless_hash_only`) are
`no-corpus`: the primary's exporter refuses a signature-free path, so they are
mirrored as chunk-set literals in `md/compose_test.go`, produced by
`md compose ... --experimental | md encode --experimental --force-chunked`.

### `gap_wsh_andor` (composer Stage 2 fold, added 2026-09-02)

`wsh(andor(pk(@0),older(144),pk(@1)))`, keyed with the journey's cosigners @0
and @1 (fingerprint 73c5da0a), encoded by the Rust primary at descriptor-mnemonic
`66bdf2f4`:

    md encode --force-chunked "<the .template>" --key @0=<xpub> --key @1=<xpub> \
      --fingerprint @0=73c5da0a --fingerprint @1=73c5da0a

It was the keyed shape that the emitter still refused, until the emitter got its
`andor` arm with the key card tie (2026-12-25): `md compile` writes `andor` for the
plainest recovery wallets, and without the arm the device could compare none of
their key cards. The arm is held by `md/testdata/andor_vectors.tsv`, whose ties and
addresses are the primary's and whose addresses Bitcoin Core 31.1 derived too. The
"can't derive" wording has the fork-built `gap_wsh_raw_pkh` now, a card with a raw
key hash (`md/underivable_fixture_test.go`).

## `md/testdata/forkbuilt/` — fixtures that are NOT vendored (F-615)

Everything above is a copy of what the Rust primary ships. This sibling
directory is the opposite: md1 chunk sets that live here because the vendored
corpus either does not carry them or is expected to stop carrying them. Two
different reasons, and they retire on different days:

| file | why it is here | when it can go |
| --- | --- | --- |
| `keyed_tr_multi_a.md1.txt`, `keyed_tr_sortedmulti_a.md1.txt` | **Pins (F-533/F-529, fork `476249f`).** These two ARE vendored today and are byte-identical copies. F-529 records that a re-vendor from the primary would DELETE them — and they are the only witnesses F-533's BIP-388 key-path-and-leaf refusal has, so the refusal would become unreproducible the day the corpus catches up. | Never on a schedule. They stay until F-533's refusal is retired or the primary ships the vectors again permanently. |
| `dup_seat_wsh_sortedmulti_k1.md1.txt`, `dup_seat_wsh_sortedmulti_k2.md1.txt`, `dup_seat_wsh_sortedmulti_k1_keyless.md1.txt` | **Fork-native (F-531).** The repeated-seat shape they carry cannot be produced by any shipped encoder, so there is nothing to vendor. `md/dup_seat_fixture_test.go` rebuilds them from the tree as an anti-decay gate. | Only with F-531's refusal. |
| `same_key_*.md1.txt`, `two_keys_*.md1.txt` | **Fork-native.** Keyed cards whose two slots hold keys at steps no tool writes: `same_key_*` meet in one key at some chain, `two_keys_*` never do. `md/same_key_fixture_test.go` rebuilds them; `gui/same_key_test.go` takes them down every road. | Only with the refusal of two seats on one key. |
| `bare_sh_520.md1.txt`, `bare_sh_521.md1.txt`, `bare_sh_689.md1.txt` | **Fork-native.** Key-less bare `sh()` cards at and over the 520 bytes of one stack element. `md/bare_sh_size_test.go` rebuilds them; `gui/bare_sh_size_test.go` takes them down every road. | Only with the refusal of a script nobody can spend. |
| `gap_wsh_raw_pkh.md1.txt` | **Fork-native.** A keyed policy that decodes and has no script on this device; no tool writes one. `md/underivable_fixture_test.go` rebuilds it. | When another shape stands for "can't derive". |

Two gates keep the pins honest, both in `md/f533_pinned_vectors_test.go`:

- `TestPinnedKeyReuseVectorsStillMatchTheVendoredCorpus` — byte-compares each
  pin against its vendored twin **while the twin exists**, and `t.Skip`s once it
  is gone. A pin that has quietly diverged is a fixture testing a policy the
  primary never shipped.
- `TestPinnedKeyReuseVectorsAreTheShapeTheyClaim` — measures the pin rather than
  trusting its name: a non-NUMS taproot internal key that reappears inside the
  taptree. A pin of anything else would leave F-533's refusal untested while
  looking covered.

**Read a pinned vector through a pin-preferring loader, never by path.**
`md.vectorChunksFor` and `gui.loadVectorChunks` both try `forkbuilt/` first and
fall back to `vectors/`. Reading `testdata/vectors/<name>.phrase.txt` directly
works today and breaks on the re-vendor; that was F-614, and
`md/policy_shape_test.go` was the last place it survived.

### Wire kind 1 (F-449 stage 3)

The primary's first vectors whose taproot internal key is Liana's unspendable
xpub (wire version 8, kind bit 1), vendored from descriptor-mnemonic
`430ea478`:

| vector | what it is for |
| --- | --- |
| `liana_taproot` | `nums_taproot`'s kind-1 twin (same tree, same path) and the **only single-string v8 card**; listed in `singleStringVectorNames` for byte and string parity. |
| `keyed_tr_liana_kofn_recovery` | `keyed_compose_preset_kofn_recovery`'s twin (same body, keys and fingerprints): the identity-distinctness pair of `TestKind0AndKind1TwinsNeverShareAnIdentity`. |
| `keyed_tr_liana_nested_two_recoveries` | the F-640 nested shape Liana accepts, over the same four keys in the same order: the structure-independence pin (`TestLianaKeyDependsOnTheLeafKeysNotTheTree`). |

`scripts/vendor-compose-vectors.sh`'s selector widened from `keyed_|compose_`
to `keyed_|compose_|liana_`, and `isComposeVectorFile` in
`md/compose_vectors_pin_test.go` widened with it. Without the second change
`liana_taproot`'s files would sit in the directory with no directory-scan
coverage (measured: the pin test did not flag them).

`liana_cases.json` is the Rust primary's copy of Liana's own golden xpubs
(SPEC §8.1), with its own pin `liana_cases.provenance.json`, written by
`scripts/vendor-liana-cases.sh`; `md/liana_test.go` checks the sha256 and
asserts exactly nine cases.

`policy_shape_cases.json` (seedhammer I-1, thresh k-of-n) is the Rust
primary's shared policy-shape vector file,
`crates/md-codec/tests/fixtures/policy_shape/cases.json`, with its own pin
`policy_shape_cases.provenance.json`, written by
`scripts/vendor-policy-shape-cases.sh`. `md/policy_shape_cases_test.go`
checks the sha256, asserts the case count, and requires the Go walk to give
Rust's shape for every case; `gui/policy_summary_anyof_test.go` reads the same
file for the device-text goldens.

Regenerate with the descriptor-mnemonic path given **explicitly** -- both
scripts default to `$HERE/../descriptor-mnemonic`, which from a worktree is a
sibling that does not exist:

```bash
scripts/vendor-compose-vectors.sh /scratch/code/shibboleth/descriptor-mnemonic
scripts/vendor-liana-cases.sh /scratch/code/shibboleth/descriptor-mnemonic
scripts/vendor-policy-shape-cases.sh /scratch/code/shibboleth/descriptor-mnemonic
```
