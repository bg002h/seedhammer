package gui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"

	"seedhammer.com/sysw"
)

// §13 D7's MECHANISM, as a test.
//
// The ruling: §3.3.2's table is the normative ORACLE, and enforcement is
// per-site — each consumption site hard-codes its one admitted class, and a
// structural test reconciles every site against the table. `admits()` has zero
// production callers and wired in it could never return false at any existing
// site (a check that cannot fail), while a wrong FUTURE site could simply omit
// the call. So the reconciliation is here, and `admits()` is its oracle.
//
// This walks every non-test `syswOffer(...)` / `.take(...)` call site by AST,
// maps site -> program through the table below, and asserts each named class
// against `admitted`. A NEW consumption site fails until it appears here with an
// admitted class, which is the property that makes this worth its weight.
//
// AND A SECOND CONSUMPTION SHAPE, added by H6 Task 8b. `syswOffer`/`take` is not
// the only way production reads the payload: a flow that wants EVERY record of
// one class ranges `s.records` and filters on `r.class`, and four such sites
// were already shipped and invisible here -- composerPayloadDigests
// (ClassHash), composerNowRecords (ClassNow) and, from H6, the two new
// `Which hash?` bands (ClassPreimage, ClassPhrase). Those are consumption by
// every definition this oracle cares about: the class is hard-coded at the
// site, and the site decides what the program may see. Leaving the shape
// unmatched is exactly "a site nobody mapped is a site nobody checked" -- and it
// was measured: H6 Task 7 added ClassPreimage and ClassPhrase to
// progWalletPolicy's admission row, and DELETING that row again left the whole
// package green, because no consumption the oracle could see named either
// class. So the matcher below also walks `r.class == sysw.ClassX` and
// `r.class != sysw.ClassX` comparisons, and those sites are registered here
// with the rest.
//
// AND ITS SWITCH FORM, `switch r.class { case sysw.ClassX: }`, which is the
// same read written the other way -- a site that keeps two classes reaches for
// a switch rather than two comparisons, and H6 Task 10's Hashlock plates flow
// and the composer door both do. Matching only the comparison would have let a
// site slip past by changing its punctuation, which is the "the defect class
// moves into the remedy" shape.

// syswConsumer is one production consumption site: the function that names a
// class, and the programs its callers belong to.
type syswConsumer struct {
	file string
	fn   string
	// progs is every program this site can run inside. More than one where a
	// shared helper serves several — the class must be admitted to ALL of them,
	// because the site cannot tell which caller it is under.
	progs []syswProgram
	why   string
}

var syswConsumers = []syswConsumer{
	{"gui.go", "newInputFlow", []syswProgram{progBackupWallet},
		"Backup Wallet's typed-menu entry; its only non-test caller is the backupWallet arm"},
	{"bundle_flow.go", "bundleFlow", []syswProgram{progBundle},
		"Engrave Bundle's first card"},
	{"bundle_flow.go", "kitCards", []syswProgram{progBundle},
		"Engrave Bundle's kit door (S1 14d/14e): the one function that reads the " +
			"session's ClassMr and ClassMDMK records; ClassMr is admitted here alone"},
	{"freetext_flow.go", "engraveTextFlowFrom", []syswProgram{progText},
		"Engrave Text"},
	{"passphrase_flow.go", "engravePassphraseFlowFrom", []syswProgram{progPassword},
		"BIP-39 Password"},
	// S4 renamed the site to the ...Titled variant: the label a per-seed entry
	// needs (SPEC 4.1) rides the screen TITLE, so the take() moved with it and
	// syswSeedPicker is now a one-line wrapper that consumes nothing.
	{"derive_xpub.go", "syswSeedPickerTitled", []syswProgram{
		progXpub, progSingleSig, progMultisig, progBip85},
		"§3.1's shared seam: seedEntryFlow's four programs. NOT the two verify " +
			"re-entries, which call seedEntryFlowTypedOnly (test 16)"},
	{"sysw_source.go", "syswPassphraseFlowTitled", []syswProgram{
		progXpub, progSingleSig, progMultisig, progBip85},
		"the four seam programs' optional-passphrase step (plan stage 13b). NOT " +
			"Backup Wallet, which refuses ClassPassphrase, and NOT the two verify " +
			"flows (§7.4) — which is why this is a wrapper and not an edit inside " +
			"passphraseFlow"},
	{"multisig.go", "supplyMultisigPolicyFlow", []syswProgram{progMultisig},
		"the supplied-md1 path (plan stage 13c)"},
	{"multisig_build.go", "buildMultisigPolicyFlow", []syswProgram{progMultisig},
		"the cosigner-card gather (plan stage 13c)"},
	{"wallet_policy.go", "walletPolicyFlow", []syswProgram{progWalletPolicy},
		"the Wallet Policy program's payload door (plan D5). TWO offers since " +
			"S2 — ClassMDMK for the card route and ClassDescriptor for §5.2's " +
			"re-encoded record, which is an outside wallet policy by definition. " +
			"Both are entries in this program's admission row and neither is a " +
			"seed class: the program never derives from a secret, so " +
			"progWalletPolicy admits none. This entry is keyed file:fn, so the " +
			"second offer needed no registration — a consumer landing in a NEW " +
			"function or file would"},
	{"multisig_build_payload.go", "buildCosignerSource", []syswProgram{progMultisig},
		"Build Policy's cosigner cards, through cardSet -- unchecked here until the " +
			"matcher grew takeAll/cardSet at composer S3"},
	{"transaction.go", "payloadTransactions", []syswProgram{progTransaction},
		"Engrave Transaction's record sweeps (ClassMt, ClassTx, ClassParent), through takeAll"},
	{"composer_sources.go", "composerKeySources", []syswProgram{progWalletPolicy},
		"the composer's key: records (§6a), admitted at Wallet Policy alone"},
	{"composer_sources.go", "composerCardSources", []syswProgram{progWalletPolicy},
		"the composer's mk1 card sources; their ties are not read at seating because " +
			"the composed policy does not exist yet (§7d)"},
	// ─── the FILTER shape (H6 Task 8b) ───────────────────────────────────────
	//
	// These range s.records and hard-code the class they keep. They are not
	// syswOffer/take sites and were invisible to this test until the matcher
	// below grew the second shape; the first two are SHIPPED sites that had
	// never been reconciled against §3.3.2 at all.
	{"composer_hash.go", "composerPayloadDigests", []syswProgram{progWalletPolicy},
		"`Which hash?` band 1: the payload's hash: digests (SPEC_hashlock_H2_device §5)"},
	{"composer_state.go", "composerBoundFrom", []syswProgram{progWalletPolicy},
		"the composer's now: record (SPEC_wallet_policy_composer §6a)"},
	{"composer_hash.go", "composerPayloadPreimages", []syswProgram{progWalletPolicy},
		"H6 §5.1 band 2: the payload's preimage PLATE records. THIS is the site " +
			"that gates progWalletPolicy's ClassPreimage cell -- Task 7 added the " +
			"cell and nothing consumed it, so deleting it again changed no test"},
	{"composer_hash.go", "composerPayloadPhrases", []syswProgram{progWalletPolicy},
		"H6 §5.1 band 3: the payload's phrase: records, UNDERIVED at row-build " +
			"time. The ClassPhrase half of the same gate"},
	{"composer_hashlock_plates.go", "hashlockPlatesRecords", []syswProgram{progWalletPolicy},
		"H6 §5.2's Hashlock plates flow lists BOTH classes through a switch; it " +
			"runs under the Wallet Policy door and builds no composition (decision 4)"},
	{"composer_door.go", "composerDoorCounts", []syswProgram{progWalletPolicy},
		"§8r's lead counts what the payload holds -- four classes through one " +
			"switch, and H6 §5.2 step 2 added the preimage/phrase pair so the lead " +
			"and the routes agree"},
	{"composer_hashlock_plates.go", "hashlockPlatesPolicy", []syswProgram{progWalletPolicy},
		"H6 §6.3's wallet locator row: an md1 record in the SAME payload is " +
			"the only source, because no payload record carries an id"},
}

// classNames maps the sysw.Class identifiers a call site can name to their
// values, so the assertion is against the same table `admits` reads.
var classNames = map[string]sysw.Class{
	"ClassMnemonic":      sysw.ClassMnemonic,
	"ClassCodex32Secret": sysw.ClassCodex32Secret,
	"ClassPassphrase":    sysw.ClassPassphrase,
	"ClassFreeText":      sysw.ClassFreeText,
	"ClassDescriptor":    sysw.ClassDescriptor,
	"ClassMDMK":          sysw.ClassMDMK,
	"ClassAddress":       sysw.ClassAddress,
	"ClassUnknown":       sysw.ClassUnknown,
	// The composer's three (SPEC_wallet_policy_composer §6a), admitted at
	// progWalletPolicy alone. A site naming one of these without an entry here
	// is reported as "names no sysw.Class constant", which is a true failure
	// with a false cause -- the worst kind to debug.
	// ClassMt and ClassTx, for the SAME reason and found by the same widening.
	// transaction.go:payloadTransactions hard-codes both and consumes through
	// takeAll, so it was invisible to the matcher until composer S3 grew it;
	// with the site now visible but its classes unmapped, the oracle reported
	// "names no sysw.Class constant" about a site that names two of them.
	"ClassMt":     sysw.ClassMt,
	"ClassTx":     sysw.ClassTx,
	"ClassParent": sysw.ClassParent,
	"ClassKey":    sysw.ClassKey,
	"ClassHash":   sysw.ClassHash,
	"ClassNow":    sysw.ClassNow,
	// H6's two, for the SAME reason again: the two new `Which hash?` bands
	// hard-code them, and a site naming an unmapped class is reported as
	// "names no sysw.Class constant" -- a true failure with a false cause.
	"ClassPreimage": sysw.ClassPreimage,
	"ClassPhrase":   sysw.ClassPhrase,
	// S1's mr1 string, admitted at progBundle alone through the kit door.
	"ClassMr": sysw.ClassMr,
}

// syswFilteredClass matches the FILTER consumption shape -- a comparison of a
// payload record's `class` field against a sysw.Class constant -- and returns
// the constant's identifier.
//
// IT MATCHES THE FIELD NAME, NOT THE RECEIVER'S TYPE, because the AST here is
// untyped: `r.class` is all there is to go on, and `class` is the field name
// syswRecord uses. The cost of that looseness is a false positive on some other
// struct with a `class` field compared against a sysw.Class constant -- which
// would be a consumption site by any reading anyway.
func syswFilteredClass(n ast.Node) (string, bool) {
	bin, ok := n.(*ast.BinaryExpr)
	if !ok || (bin.Op != token.EQL && bin.Op != token.NEQ) {
		return "", false
	}
	field, ok := bin.X.(*ast.SelectorExpr)
	if !ok || field.Sel.Name != "class" {
		return "", false
	}
	sel, ok := bin.Y.(*ast.SelectorExpr)
	if !ok {
		return "", false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || pkg.Name != "sysw" {
		return "", false
	}
	if _, known := classNames[sel.Sel.Name]; !known {
		return "", false
	}
	return sel.Sel.Name, true
}

// syswSwitchedClasses matches the SWITCH form of the same read --
// `switch r.class { case sysw.ClassX, sysw.ClassY: ... }` -- and returns every
// sysw.Class constant any of its cases names.
//
// A site that keeps TWO classes writes a switch rather than two comparisons
// (H6 §5.2's flow keeps ClassPreimage and ClassPhrase; the door counts four
// classes at once), so matching only the comparison form would let a site slip
// past this oracle by changing its punctuation.
func syswSwitchedClasses(n ast.Node) ([]string, bool) {
	sw, ok := n.(*ast.SwitchStmt)
	if !ok || sw.Tag == nil {
		return nil, false
	}
	field, ok := sw.Tag.(*ast.SelectorExpr)
	if !ok || field.Sel.Name != "class" {
		return nil, false
	}
	var out []string
	for _, stmt := range sw.Body.List {
		cc, ok := stmt.(*ast.CaseClause)
		if !ok {
			continue
		}
		for _, e := range cc.List {
			sel, ok := e.(*ast.SelectorExpr)
			if !ok {
				continue
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || pkg.Name != "sysw" {
				continue
			}
			if _, known := classNames[sel.Sel.Name]; known {
				out = append(out, sel.Sel.Name)
			}
		}
	}
	return out, len(out) > 0
}

// syswCheckSite reconciles one site against §3.3.2, shared by both shapes.
//
// ClassUnknown IS EXEMPT, and by construction rather than convenience. It is
// the inert class -- "offered to nobody and reach no screen"
// (sysw/descriptor.go:46-48) -- so §3.3.2 refuses it to every program and
// TestUnknownIsRefusedEverywhere pins that whole row on its own. A site naming
// it is therefore never a consumption: composerDoorCounts names it to COUNT
// what will NOT be used, which is the opposite of consuming it, and reporting
// that as an admission violation would be the oracle refusing a site for
// saying so.
func syswCheckSite(t *testing.T, file, fn, class string, index map[string]syswConsumer) {
	t.Helper()
	if class == "ClassUnknown" {
		return
	}
	key := file + ":" + fn
	c, mapped := index[key]
	if !mapped {
		t.Errorf("NEW consumption site %s (class %s) is not in "+
			"syswConsumers — add it with the programs it runs inside, so "+
			"§3.3.2's table can be checked against it. This is the whole "+
			"point of this test: a site nobody mapped is a site nobody "+
			"checked", key, class)
		return
	}
	for _, p := range c.progs {
		if !admits(p, classNames[class]) {
			t.Errorf("%s names %s, which §3.3.2 REFUSES to program %d (%s)",
				key, class, p, c.why)
		}
	}
}

func TestEverySyswConsumptionSiteNamesAnAdmittedClass(t *testing.T) {
	index := map[string]syswConsumer{}
	for _, c := range syswConsumers {
		index[c.file+":"+c.fn] = c
	}

	ents, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("reading gui: %v", err)
	}
	fset := token.NewFileSet()
	var sites int
	for _, e := range ents {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parsing %s: %v", name, err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			// sysw_session.go declares syswOffer and take THEMSELVES. They are
			// the helpers, not consumption sites: the class they handle is the
			// caller's argument, and checking them would be checking a
			// parameter name.
			if name == "sysw_session.go" {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				// The FILTER shape: `r.class == sysw.ClassX` / `!=`, which is
				// how a flow that wants every record of one class reads the
				// payload. Checked first because it is not a CallExpr at all.
				if cls, ok := syswFilteredClass(n); ok {
					sites++
					syswCheckSite(t, name, fn.Name.Name, cls, index)
					return true
				}
				if classes, ok := syswSwitchedClasses(n); ok {
					sites++
					for _, cls := range classes {
						syswCheckSite(t, name, fn.Name.Name, cls, index)
					}
					return true
				}
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				// PREFIX, not equality. S4 added ...Titled wrappers so a per-seed
				// entry can name its slot on screen, and matching the exact name
				// would have let the take() slide into a variant this oracle
				// cannot see -- a consumption site nobody mapped, which is the one
				// thing this test exists to prevent.
				var isOffer, isTake bool
				switch fun := call.Fun.(type) {
				case *ast.Ident:
					isOffer = strings.HasPrefix(fun.Name, "syswOffer")
				case *ast.SelectorExpr:
					// `take`, AND the two set-shaped consumptions. Matching
					// `take` alone left three shipped sites unchecked --
					// multisig_build_payload.go's cosigner source and
					// transaction.go's two record sweeps -- because a set is
					// not the shape `take` serves and they reach for takeAll
					// and cardSet instead. The composer's own sources would
					// have been a fourth, which is what made the gap worth
					// closing rather than noting.
					switch fun.Sel.Name {
					case "take", "takeAll", "cardSet":
						isTake = true
					}
				}
				if !isOffer && !isTake {
					return true
				}
				// The class is whichever argument names a sysw.Class constant.
				var class string
				for _, a := range call.Args {
					sel, ok := a.(*ast.SelectorExpr)
					if !ok {
						continue
					}
					if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "sysw" {
						if _, known := classNames[sel.Sel.Name]; known {
							class = sel.Sel.Name
						}
					}
				}
				if class == "" {
					t.Errorf("%s:%s consumes from the payload without naming a "+
						"sysw.Class constant — §13 D7's enforcement is that each site "+
						"HARD-CODES its one admitted class, and a site that computes "+
						"the class cannot be reconciled against §3.3.2 at all",
						name, fn.Name.Name)
					return true
				}
				sites++
				key := name + ":" + fn.Name.Name
				c, mapped := index[key]
				if !mapped {
					t.Errorf("NEW consumption site %s (class %s) is not in "+
						"syswConsumers — add it with the programs it runs inside, so "+
						"§3.3.2's table can be checked against it. This is the whole "+
						"point of this test: a site nobody mapped is a site nobody "+
						"checked", key, class)
					return true
				}
				for _, p := range c.progs {
					if !admits(p, classNames[class]) {
						t.Errorf("%s names %s, which §3.3.2 REFUSES to program %d (%s)",
							key, class, p, c.why)
					}
				}
				return true
			})
		}
	}
	if sites < len(syswConsumers) {
		t.Errorf("INCONCLUSIVE: only %d consumption sites found for %d mapped "+
			"entries — a mapped site has vanished and this test now guards less "+
			"than it claims", sites, len(syswConsumers))
	}
	t.Logf("%d consumption sites reconciled against §3.3.2", sites)
}

// The other direction, and the one an oracle test cannot give on its own: the
// helper that reaches the payload for the four SEAM programs must not be
// reachable from a program whose row refuses the class.
//
// syswPassphraseFlow is one site serving four programs, so the test above checks
// it against those four and would say nothing if backupWalletFlow started
// calling it — which is exactly the defect plan stage 13b's literal wording
// would have introduced, because passphraseFlow has NINE call sites (measured;
// the plan says four and an earlier correction said ten) and three of
// them must never see a payload passphrase.
func TestTheSeamPassphraseOfferReachesOnlyProgramsThatAdmitIt(t *testing.T) {
	// The five sites, in the four programs §3.3.2 admits ClassPassphrase to.
	want := map[string]int{
		"derive_xpub.go": 1, // Account Xpub
		"bip85.go":       1, // BIP-85 Child Seed
		"singlesig.go":   1, // Engrave Single-Sig
		"multisig.go":    1, // Engrave Multisig, supplied policy
		// SINCE the fable review r0 fold, Engrave Multisig (built policy)
		// reaches the offer through seedPassphraseStep, which lives in
		// multisig_build_slots.go. It is ONE helper because that flow and the
		// composer carried a byte-identical "Back is not a decline" defect
		// (lens 4 I-2) and two copies of the fix would drift; the row moves
		// with the call rather than the file keeping a row it no longer
		// earns. Both programs still admit ClassPassphrase under §3.3.2.
		"multisig_build_slots.go": 1, // Engrave Multisig (built policy), and the composer
		"sysw_source.go":          1, // the declaration itself
	}
	// And the callers that must keep the plain keyboard. Named individually,
	// with the rule each one would break.
	forbidden := map[string]string{
		"gui.go":              "Backup Wallet REFUSES ClassPassphrase (§3.3.2): it engraves the mnemonic itself and the passphrase is never engraved and never in the QR",
		"singlesig_verify.go": "§7.4: a verify must not take its re-derivation input from the session",
		"multisig_verify.go":  "§7.4: a verify must not take its re-derivation input from the session",
		"slip39_polish.go":    "that is a SLIP-39 passphrase, not a BIP-39 one — a different secret entirely",
	}

	ents, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("reading gui: %v", err)
	}
	fset := token.NewFileSet()
	got := map[string]int{}
	for _, e := range ents {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parsing %s: %v", name, err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			// PREFIX again, for the reason the site scanner gives: a verify flow
			// calling syswPassphraseFlowTitled reaches the payload exactly as far
			// as one calling syswPassphraseFlow, and an exact match would let it.
			if id, ok := n.(*ast.Ident); ok && strings.HasPrefix(id.Name, "syswPassphraseFlow") {
				got[name]++
			}
			return true
		})
	}
	for file, why := range forbidden {
		if got[file] > 0 {
			t.Errorf("%s reaches the payload's passphrase — %s", file, why)
		}
	}
	for file, n := range want {
		if got[file] < n {
			t.Errorf("%s no longer offers the payload's passphrase (%d of %d) — "+
				"§3.3.2 admits ClassPassphrase to it, and stage 13b is what served "+
				"the cell", file, got[file], n)
		}
	}
	if len(got) == 0 {
		t.Fatal("INCONCLUSIVE: syswPassphraseFlow is named nowhere, so this test " +
			"guards nothing")
	}
}
