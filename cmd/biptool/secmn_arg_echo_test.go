package main

import "testing"

// secmn batch E (sh11-s1o-sm1-leftover-arg-echo, sh-biptool-leftover-arg-echo,
// sh-biptool-verb-format-echo): a refusal never prints back an argument that
// could be a share, a word or a key typed in the wrong place. An option-shaped
// argument (leading '-') is still quoted: no input biptool takes starts with
// '-', and the flag package already prints an undefined one.
func TestSecmnBiptoolArgNotEchoed(t *testing.T) {
	const share = "MS12NAMEA320ZYXWVUTSRQPNMLKJHGFEDCAXRPP870HKKQRM"
	const ac = share + "\nMS12NAMECACDEFGHJKLMNPQRSTUVWXYZ023FTR2GDZMPY6PN\n"
	s := []byte(fixArgsShare0f)
	fixArgsWantRefusal(t, []fixArgsRefusal{
		{nil, "rand " + share, "biptool: rand: unexpected argument (the value is not shown)\n"},
		{nil, "seed " + share, "biptool: seed: unexpected argument (the value is not shown)\n"},
		{[]byte(ac), "interpolate " + share, "biptool: interpolate: unexpected argument (the value is not shown)\n"},
		{s, "derive xpub " + share, "biptool: derive: unexpected argument after format \"xpub\" (the value is not shown)\n"},
		{s, "derive " + share, "biptool: derive: unknown format (the value is not shown)\n"},
		{s, share, "biptool: unknown command (the value is not shown)\n"},
		{s, "abandon", "biptool: unknown command (the value is not shown)\n"},
		// Option-shaped: still quoted.
		{s, "derive xpub -path m/83696968h/32h/0h", "biptool: derive: unexpected argument \"-path\" after format \"xpub\"\n"},
		{nil, "rand -n 64 -- -x", "biptool: rand: unexpected argument \"-x\"\n"},
		{s, "derive -- -bogus", "biptool: derive: unknown format \"-bogus\"\n"},
		{s, "-h", "biptool: unknown command: \"-h\"\n"},
	})
}
