package gui

// A plate that carries the fingerprint of the wallet WITH a passphrase, a words
// plate or the key card of an account, can say that a passphrase is needed
// (F-205). The holder chooses; the passphrase itself is never put on the plate.

const (
	passphraseNeededLine = "PASSPHRASE NEEDED"

	passphraseNoteWordsLead = "These words alone do not open that wallet. Say so on the plate?"
	passphraseNoteKeyLead   = "The words alone do not lead to this key. Say so on the plates?"
)

// passphraseNoteChoice asks for the line. "Yes" stands first. ok is false on
// Back.
func passphraseNoteChoice(ctx *Context, th *Colors, lead string) (line string, ok bool) {
	cs := &ChoiceScreen{
		Title:   "Passphrase needed",
		Lead:    lead,
		Choices: []string{"Yes", "No"},
	}
	sel, ok := cs.Choose(ctx, th)
	if !ok || sel != 0 {
		return "", ok
	}
	return passphraseNeededLine, true
}
