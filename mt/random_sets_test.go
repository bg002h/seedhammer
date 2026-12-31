package mt

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// Lists of strings made from random signed transactions of a regtest node, whole
// and spoiled. Read as the SeedHammer reads a payload (grouped by set number) and
// as one set, a list gives the transactions that the node signed, under its txid
// and wtxid, or nothing.
func TestStringsGiveTheTransactionThatCoreNamesOrNothing(t *testing.T) {
	data, err := os.ReadFile("testdata/random_sets_v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Transactions []struct{ Raw, Txid, Wtxid string }
		Cases        []struct {
			Kind    string
			Strings []string
			Takes   []string
		}
	}
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Transactions) == 0 || len(v.Cases) == 0 {
		t.Fatal("no cases")
	}
	originals := map[string]string{}
	for _, tx := range v.Transactions {
		originals[tx.Wtxid] = tx.Txid + " " + tx.Raw
	}
	same := func(kind string, tx Tx) {
		t.Helper()
		if got := tx.TxidDisplay + " " + hex.EncodeToString(tx.Raw); originals[tx.WtxidDisplay] != got {
			t.Errorf("%s: read wtxid %s, which is not a transaction of the node", kind, tx.WtxidDisplay)
		}
	}
	for _, c := range v.Cases {
		sets := map[uint32][]string{}
		for _, s := range c.Strings {
			if h, err := ParseHeader(s); err == nil {
				sets[h.ChunkSetID] = append(sets[h.ChunkSetID], s)
			}
		}
		var read []string
		for _, set := range sets {
			if tx, err := Decode(set); err == nil {
				same(c.Kind, tx)
				read = append(read, tx.WtxidDisplay)
			}
		}
		slices.Sort(read)
		want := slices.Clone(c.Takes)
		slices.Sort(want)
		if !slices.Equal(read, want) {
			t.Errorf("%s: read %v, want %v", c.Kind, read, want)
		}
		if tx, err := Decode(c.Strings); err == nil {
			same(c.Kind, tx)
			if !slices.Contains(c.Takes, tx.WtxidDisplay) {
				t.Errorf("%s: read as one set it gives %s, want one of %v", c.Kind, tx.WtxidDisplay, c.Takes)
			}
		}
	}
}
