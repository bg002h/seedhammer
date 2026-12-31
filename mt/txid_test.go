package mt

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
)

// unsignedForm is raw with every scriptSig empty and no witness, and whether raw had
// a scriptSig.
func unsignedForm(t *testing.T, raw []byte) (bare []byte, scriptSig bool) {
	t.Helper()
	p := &parser{buf: raw}
	need := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := p.take(4)
	need(err)
	bare = append(bare, raw[:4]...)
	if raw[4] == 0 {
		p.pos = 6
	}
	from := p.pos
	in, err := p.count()
	need(err)
	bare = append(bare, raw[from:p.pos]...)
	for range in {
		from = p.pos
		_, err := p.take(36)
		need(err)
		bare = append(append(bare, raw[from:p.pos]...), 0)
		n, err := p.bytesLen()
		need(err)
		scriptSig = scriptSig || n > 0
		from = p.pos
		_, err = p.take(4)
		need(err)
		bare = append(bare, raw[from:p.pos]...)
	}
	from = p.pos
	out, err := p.count()
	need(err)
	for range out {
		_, err := p.take(8)
		need(err)
		_, err = p.bytesLen()
		need(err)
	}
	bare = append(bare, raw[from:p.pos]...)
	return append(bare, raw[len(raw)-4:]...), scriptSig
}

// TestSigningChangesTheTxidOfAScriptSigInput is what the device's sentence on the
// txid of an unsigned transaction rests on: a scriptSig is a part of what the txid is
// taken over (BIP-141), a witness is not. The rows are signed by Core.
func TestSigningChangesTheTxidOfAScriptSigInput(t *testing.T) {
	raw, err := os.ReadFile("testdata/signed_by_script_v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Vectors []struct{ Name, Txid, Hex string } `json:"vectors"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	with, without := 0, 0
	for _, v := range doc.Vectors {
		body, err := hex.DecodeString(v.Hex)
		if err != nil {
			t.Fatal(err)
		}
		bare, scriptSig := unsignedForm(t, body)
		unsigned, err := ParseTx(bare)
		if err != nil {
			t.Fatalf("%s: %v", v.Name, err)
		}
		if (unsigned.TxidDisplay != v.Txid) != scriptSig {
			t.Errorf("%s: a scriptSig %v, txid %s, unsigned %s", v.Name, scriptSig, v.Txid, unsigned.TxidDisplay)
		}
		if scriptSig {
			with++
		} else {
			without++
		}
	}
	if with == 0 || without == 0 {
		t.Fatalf("%d rows with a scriptSig and %d without: both are needed", with, without)
	}
}
