package md

import (
	"errors"
	"testing"
)

// Bug hunt 2026-11-25 SH#3: four hand-built md1 cards, each with a valid BCH
// checksum, that the Rust primary refuses to decode and this port used to
// accept (deriving @0 from the overridden <2;3>/* in the first). The refusals
// are md-codec's: validate_use_site_overrides_canonical (0.37.0),
// validate_no_empty_origin_overrides (0.42.0) and tlv.rs reject_non_zero_pad
// (0.41.0). Each string's Rust verdict was taken from `md decode` (md-cli
// built from descriptor-mnemonic dca903fc) and is quoted below. The cards are
// the same five payloads under the wire-version-1 header; the longer header
// moves the dirty pad from 2 bits to 5.
func TestDecodeRefusesWhatRustRefuses(t *testing.T) {
	for _, tc := range []struct {
		name, card string
		want       error
		rust       string
	}{
		{"baseline-override", "md1pqpm6jzzqqvqqt8q2zcqda3h6z565fusd", errBaselineUseSiteOverride,
			"use-site override keyed on baseline @0; @0 cannot be overridden"},
		{"redundant-override", "md1pq2tvyyy4qqxppcg2qk8qqxqys5qtx5f0qarz", errRedundantUseSiteOverride,
			"redundant use-site override for @1; equals the baseline use-site path"},
		{"empty-origin-override", "md1pqpm6jzzqqvqr8qq2tcqgv5dyfqkw", errEmptyOriginOverride,
			"origin-path override for @0 is present but empty (zero components)"},
		{"dirty-pad-in-last-symbol", "md1pqqgqpsph23630c38ztf5", errMalformedPayloadPadding, "malformed payload padding: 2 trailing pad bit(s) were not all zero"},
		{"dirty-pad", "md1pqpm6jzzqqvqg8rhznmzfjg0pm", errMalformedPayloadPadding,
			"malformed payload padding: 5 trailing pad bit(s) were not all zero"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Decode(tc.card)
			if !errors.Is(err, tc.want) {
				t.Fatalf("Decode(%s) = %v, want %v (Rust: %q)", tc.card, err, tc.want, tc.rust)
			}
		})
	}
	// The same payload with a ZERO pad is a good card in both implementations
	// (Rust: wpkh(@0/<0;1>/*)), so the pad check refuses the bits, not the card.
	if _, err := Decode("md1pqpm6jzzqqvqqsyjsnv47u0svk"); err != nil {
		t.Fatalf("the clean-pad twin no longer decodes: %v", err)
	}
}
