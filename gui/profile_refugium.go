//go:build refugium

package gui

// The Refugium build profile (Refugium plan F7, decision D1): a Go build tag,
// because -ldflags -X cannot remove code and this build's guarantees are about
// what is ABSENT from the binary.
//
//   - NFC is off for the whole power cycle (D3): no reader is ever read
//     (startScanner, nfcAvailable) and no screen offers or asks for a scan.
//   - The lock-boot OTP writer and the FOREVERLAURA! QA command are not in the
//     build (debugcmd_refugium.go; cmd/controller's lockboot_refugium.go), and
//     neither are the typed QA proof triggers (prooftriggers_refugium.go).
//   - A BIP-39 passphrase is taken only as typed on the device, where the
//     default build asks for one; a payload holding a pass: record is refused
//     at load.
//   - No QR of an ms1 string is engraved: the string carries its own error
//     correction. An ms1 seed card gets a SeedQR of the seed's words instead
//     (ms1_qr_gate.go), and so does a secret recovered from a share set. A
//     share, or a card whose seed is not a plain 12 or 24 word English seed,
//     is cut as text only. Engrave Text offers its QR as the default build does.
//
// gui/refugium_build_test.go polices every *_refugium.go file: each has a
// `X && !refugium` twin and carries none of the forbidden literals.

const refugiumProfile = true

// firmwareLabel stands before the version on the start screen: the one place
// where a person can see which of the two builds the machine runs.
const firmwareLabel = "Refugium: "

// proofTriggersEnabled gates every proof-trigger comparison. It is a separate
// switch rather than a disabled trigger value because a trigger set to "" would
// FIRE on an empty passphrase or an empty text field.
const proofTriggersEnabled = false
