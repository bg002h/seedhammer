#!/usr/bin/env python3
"""Make random transactions that Bitcoin Core signs, whole and with signatures
missing, with Core's verdict on each input. The scripts are those a wallet builds
from `thresh`, from a choice between multisigs, from taproot's `multi_a` and from
every simpler kind.

Core's signer makes every signature (`signrawtransactionwithwallet`). An input is
one of three forms:

  whole    signed with all keys
  partial  what Core leaves when its wallet holds only a part of the keys
  empty_*, drop_*   a finished input with one signature, or all, emptied or left out

Each input that is not whole is judged on its own, among finished ones, and the
transaction as a whole is judged too (`testmempoolaccept`).

Fields of an input: `core` whether it is finished; `says` what a reader that sees
only the transaction can say (`signed`, `unsigned`, or `unknown` for the signatures
of a bare multisig, whose script is in the coin); `not_all` the hash types other
than SIGHASH_ALL that stand on its signatures.

Keys come from the seed of the run and hold nothing; regtest.

Usage: scripts/gen-signed-by-script.py <new-empty-datadir> <count> <seed> <out.json>
Needs bitcoind (31.1) on PATH. RPCPORT in the environment sets the port.
"""

import base64
import hashlib
import http.client
import json
import os
import random
import subprocess
import sys

RPCPORT = int(os.environ.get("RPCPORT", "28963"))
NAMES = {0: "DEFAULT", 1: "ALL", 2: "NONE", 3: "SINGLE", 0x81: "ALL|ANYONECANPAY",
         0x82: "NONE|ANYONECANPAY", 0x83: "SINGLE|ANYONECANPAY"}

# kind: (descriptor, keys). {n} is a key, {s} the blocks of a timelock, {i} an
# internal key that no wallet has.
KINDS = {
    "p2pkh": ("pkh({0})", 1),
    "p2wpkh": ("wpkh({0})", 1),
    "p2sh_p2wpkh": ("sh(wpkh({0}))", 1),
    "p2sh_pk": ("sh(pk({0}))", 1),
    "p2sh_pkh": ("sh(pkh({0}))", 1),
    "p2sh_multi": ("sh(multi(2,{0},{1},{2}))", 3),
    "taproot": ("tr({0})", 1),
    "taproot_pk": ("tr({i},pk({0}))", 1),
    "taproot_multi_a": ("tr({i},multi_a(2,{0},{1},{2}))", 3),
    "taproot_multi_a_3of5": ("tr({i},multi_a(3,{0},{1},{2},{3},{4}))", 5),
    "taproot_multi_a_1of2": ("tr({i},multi_a(1,{0},{1}))", 2),
    "taproot_multi_a_older": ("tr({i},and_v(v:multi_a(2,{0},{1}),older({s})))", 2),
    "taproot_thresh": ("tr({i},thresh(2,pk({0}),s:pk({1}),s:pk({2})))", 3),
    "taproot_choice": ("tr({i},or_i(and_v(v:multi_a(2,{0},{1}),older({s})),multi_a(2,{2},{3})))", 4),
    "taproot_two_leaves": ("tr({i},{{multi_a(2,{0},{1}),and_v(v:multi_a(2,{2},{3}),older({s}))}})", 4),
}
for name, wrap in {"p2wsh": "wsh(%s)", "p2sh_p2wsh": "sh(wsh(%s))"}.items():
    for script, body, keys in [
        ("pkh", "pkh({0})", 1),
        ("multi", "multi(3,{0},{1},{2},{3},{4})", 5),
        ("thresh", "thresh(2,pk({0}),s:pk({1}),s:pk({2}))", 3),
        ("thresh_3of4", "thresh(3,pk({0}),s:pk({1}),s:pk({2}),s:pk({3}))", 4),
        ("thresh_pkh", "thresh(2,pkh({0}),s:pk({1}),a:pkh({2}))", 3),
        ("thresh_older", "thresh(2,pk({0}),s:pk({1}),sln:older({s}))", 2),
        ("thresh_multi", "thresh(2,multi(1,{0},{1}),a:multi(2,{2},{3}),a:pkh({4}))", 5),
        ("choice_or_i", "or_i(multi(2,{0},{1}),multi(2,{2},{3},{4}))", 5),
        ("choice_or_d", "or_d(multi(2,{0},{1}),and_v(v:multi(2,{2},{3}),older({s})))", 4),
        ("choice_three", "or_i(multi(2,{0},{1}),or_i(multi(3,{2},{3},{4}),and_v(v:pk({5}),older({s}))))", 6),
        ("or_b", "or_b(pk({0}),s:pk({1}))", 2),
        ("or_c", "t:or_c(pk({0}),and_v(v:pkh({1}),v:older({s})))", 2),
        ("and_b", "and_b(pk({0}),s:pk({1}))", 2),
        ("and_two_multi", "and_v(v:multi(1,{0},{1}),multi(2,{2},{3}))", 4),
        ("andor", "andor(multi(2,{0},{1}),older({s}),pk({2}))", 3),
        ("or_later", "or_d(pk({0}),and_v(v:pkh({1}),older({s})))", 2),
    ]:
        KINDS[f"{name}_{script}"] = (wrap % body, keys)

ALPHABET = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"


def wif(key):
    b = b"\xef" + key + b"\x01"
    b += hashlib.sha256(hashlib.sha256(b).digest()).digest()[:4]
    n, text = int.from_bytes(b, "big"), ""
    while n:
        n, r = divmod(n, 58)
        text = ALPHABET[r] + text
    return text


def varint(n):
    return bytes([n]) if n < 0xFD else b"\xfd" + n.to_bytes(2, "little")


def push(b):
    n = len(b)
    if n < 0x4C:
        return bytes([n]) + b
    return (b"\x4c" + bytes([n]) if n < 0x100 else b"\x4d" + n.to_bytes(2, "little")) + b


class Tx:
    """A transaction read into its inputs (outpoint, items of the scriptSig,
    sequence, witness) and outputs."""

    def __init__(self, raw):
        self.raw, self.at = raw, 4
        segwit = raw[4] == 0
        self.at += 2 * segwit
        self.inputs = []
        for _ in range(self.number()):
            outpoint, script_sig = self.take(36), self.take(self.number())
            self.inputs.append([outpoint, pushes(script_sig), self.take(4), []])
        start = self.at
        for _ in range(self.number()):
            self.take(8)
            self.take(self.number())
        self.outputs = raw[start : self.at]
        for i in self.inputs if segwit else []:
            i[3] = [self.take(self.number()) for _ in range(self.number())]
        self.lock = self.take(4)
        assert self.at == len(raw)

    def take(self, n):
        self.at += n
        return self.raw[self.at - n : self.at]

    def number(self):
        n = self.take(1)[0]
        return int.from_bytes(self.take(2), "little") if n == 0xFD else n

    def write(self, stacks):
        """The transaction with other scriptSigs and witnesses."""
        segwit = any(w for _, w in stacks)
        b = self.raw[:4] + (b"\x00\x01" if segwit else b"") + varint(len(self.inputs))
        for i, (items, _) in zip(self.inputs, stacks):
            script_sig = b"".join(map(push, items))
            b += i[0] + varint(len(script_sig)) + script_sig + i[2]
        b += self.outputs
        for _, w in stacks if segwit else []:
            b += varint(len(w)) + b"".join(varint(len(x)) + x for x in w)
        return (b + self.lock).hex()

    def stacks(self):
        return [(i[1], i[3]) for i in self.inputs]


def pushes(script):
    items = []
    while script:
        n, at = script[0], 1
        if n == 0x4C:
            n, at = script[1], 2
        elif n == 0x4D:
            n, at = int.from_bytes(script[1:3], "little"), 3
        assert n <= 520, script.hex()
        items.append(script[at : at + n])
        script = script[at + n :]
    return items


class Input:
    def __init__(self, rng):
        self.k = 0
        if rng.random() < 0.08:
            n = rng.randrange(1, 4)
            self.k = rng.randrange(1, n + 1)
            self.kind, text = "bare_multisig", f"multi({self.k},{','.join('{%d}' % i for i in range(n))})"
        else:
            self.kind = rng.choice(list(KINDS))
            text, n = KINDS[self.kind]
        self.text, self.n = text, n
        self.keys = [wif(rng.randbytes(32)) for _ in range(n)]
        self.internal = wif(rng.randbytes(32))
        self.held = set(rng.sample(range(n), rng.randrange(0, n)))
        self.blocks = rng.randrange(1, 11)
        self.sequence = self.blocks if "{s}" in text else 0xFFFFFFFD

    def descriptor(self, held):
        keys = [self.keys[i] if i in held else self.pubs[i] for i in range(self.n)]
        return self.text.format(*keys, i=self.internal_pub, s=self.blocks)

    def signatures(self, stack):
        """The places of the signatures among the items of a finished input."""
        items = stack[1] or stack[0]
        if self.kind.startswith("taproot"):
            last = 0 if self.kind == "taproot" else 2
            return [n for n, x in enumerate(items[: len(items) - last]) if len(x) in (64, 65)]
        return [n for n, x in enumerate(items) if 68 <= len(x) <= 73 and x[0] == 0x30 and x[1] == len(x) - 3]


def cut(rng, i, stack):
    """A finished input with a signature, or all of them, emptied or left out."""
    form = rng.choice(["empty_one", "empty_one", "drop_one", "empty_all", "drop_all"])
    at = i.signatures(stack)
    gone = {rng.choice(at)} if form.endswith("one") else set(at)
    in_witness = bool(stack[1])
    items = stack[1] if in_witness else stack[0]
    if form.startswith("empty"):
        items = [b"" if n in gone else x for n, x in enumerate(items)]
    else:
        items = [x for n, x in enumerate(items) if n not in gone]
    return form, (stack[0], items) if in_witness else (items, [])


def main(datadir, count, seed, out):
    rng = random.Random(seed)
    base = ["-regtest", f"-datadir={datadir}", f"-rpcport={RPCPORT}"]
    subprocess.run(["bitcoind", *base, "-daemonwait", "-listen=0", "-connect=0", "-keypool=1", "-fallbackfee=0.0001"], check=True)
    with open(f"{datadir}/regtest/.cookie") as f:
        login = {"Authorization": "Basic " + base64.b64encode(f.read().encode()).decode()}

    def rpc(method, *params, wallet=None):
        c = http.client.HTTPConnection("127.0.0.1", RPCPORT, timeout=900)
        c.request("POST", f"/wallet/{wallet}" if wallet else "/", json.dumps({"method": method, "params": params, "id": 1}), login)
        r = json.loads(c.getresponse().read())
        c.close()
        if r["error"]:
            raise RuntimeError(f"{method}: {r['error']}")
        return r["result"]

    def described(text):
        return rpc("getdescriptorinfo", text)

    rows = []
    try:
        node = rpc("getnetworkinfo")["subversion"]
        rpc("createwallet", "miner")
        home = rpc("getnewaddress", "", "bech32", wallet="miner")
        rpc("generatetoaddress", 110, home)
        batch = 0
        while len(rows) < count:
            batch += 1
            size = min(100, count - len(rows))
            txs = [[Input(rng) for _ in range(rng.choice([1, 1, 1, 2, 2, 3, 4]))] for _ in range(size)]
            flat = [i for tx in txs for i in tx]
            hot, part, cold = (f"{w}{batch}" for w in ("hot", "part", "cold"))
            for w, watch in ((hot, False), (part, False), (cold, True)):
                rpc("createwallet", w, watch, True)
            lots = {hot: [], part: [], cold: []}
            for i in flat:
                i.pubs = [described(f"pk({k})")["descriptor"][3:69] for k in i.keys]
                i.internal_pub = described(f"pk({i.internal})")["descriptor"][3:69]
                for w, held in ((hot, set(range(i.n))), (part if i.held else cold, i.held)):
                    text = i.descriptor(held)
                    lots[w].append({"desc": f"{text}#{described(text)['checksum']}", "timestamp": "now"})
                if i.kind == "bare_multisig":
                    keys = b"".join(push(bytes.fromhex(p)) for p in i.pubs)
                    i.spk = (bytes([0x50 + i.k]) + keys + bytes([0x50 + i.n]) + b"\xae").hex()
                else:
                    address = rpc("deriveaddresses", described(i.descriptor(set()))["descriptor"])[0]
                    i.spk = rpc("validateaddress", address)["scriptPubKey"]
            for w, descs in lots.items():
                for r in rpc("importdescriptors", descs, wallet=w) if descs else []:
                    assert r["success"], r
            body = b"\x02\x00\x00\x00\x00" + varint(len(flat))
            for i in flat:
                spk = bytes.fromhex(i.spk)
                body += (100_000).to_bytes(8, "little") + varint(len(spk)) + spk
            fund = rpc("fundrawtransaction", (body + bytes(4)).hex(), {"changePosition": len(flat), "fee_rate": 20}, False, wallet="miner")
            signed = rpc("signrawtransactionwithwallet", fund["hex"], wallet="miner")
            txid = rpc("sendrawtransaction", signed["hex"], 0)
            # Every relative timelock here is over.
            rpc("generatetoaddress", 12, home)
            for vout, i in enumerate(flat):
                i.vout = vout

            def finished(raw):
                r = rpc("testmempoolaccept", [raw], 0)[0]
                return r["allowed"], r.get("reject-details", r.get("reject-reason"))

            for inputs in txs:
                name = rng.choice([0, 1, 1, 2, 3, 0x81, 0x82, 0x83]) if rng.random() < 0.6 else 0
                outs = max(rng.randrange(1, 4), len(inputs) if name & 3 == 3 else 1)
                body = b"\x02\x00\x00\x00" + varint(len(inputs))
                for i in inputs:
                    body += bytes.fromhex(txid)[::-1] + i.vout.to_bytes(4, "little") + b"\x00" + i.sequence.to_bytes(4, "little")
                body += varint(outs)
                for _ in range(outs):
                    body += (90_000 * len(inputs) // outs).to_bytes(8, "little") + b"\x16\x00\x14" + rng.randbytes(20)
                body = (body + bytes(4)).hex()
                whole = rpc("signrawtransactionwithwallet", body, [], NAMES[name], wallet=hot)
                assert whole["complete"], whole
                tx = Tx(bytes.fromhex(whole["hex"]))
                good = tx.stacks()
                assert finished(tx.write(good))[0], (finished(tx.write(good)), [i.kind for i in inputs])
                left = rpc("signrawtransactionwithwallet", body, [], NAMES[name], wallet=part)["hex"]
                left = rpc("signrawtransactionwithwallet", left, [], NAMES[name], wallet=cold)["hex"]
                left = Tx(bytes.fromhex(left)).stacks()
                stacks, built = list(good), []
                for n, i in enumerate(inputs):
                    form, p = "whole", rng.random()
                    if p < 0.2:
                        form, stacks[n] = "partial", left[n]
                    elif p < 0.5:
                        form, stacks[n] = cut(rng, i, good[n])
                    core = True
                    if form != "whole":
                        core = finished(tx.write([stacks[n] if m == n else g for m, g in enumerate(good)]))[0]
                    says = "signed" if core else "unsigned"
                    if i.kind == "bare_multisig":
                        held = len(i.signatures(stacks[n]))
                        says = "unknown" if held and stacks[n][0].count(b"") == 1 else "unsigned"
                    items = stacks[n][1] or stacks[n][0]
                    types = {items[m][-1] if len(items[m]) != 64 else 1 for m in i.signatures(stacks[n])}
                    built.append({"kind": i.kind, "form": form, "core": core, "says": says, "not_all": sorted(types - {1})})
                raw = tx.write(stacks)
                valid = all(i["core"] for i in built)
                assert finished(raw)[0] == valid, (built, finished(raw))
                if raw[8:12] == "0001" and not any(w for _, w in stacks):
                    raise AssertionError("a marker without a witness")
                rows.append({"name": f"script_{len(rows)}", "txid": rpc("decoderawtransaction", raw)["txid"], "inputs": built, "hex": raw})
    finally:
        subprocess.run(["bitcoin-cli", *base, "stop"], check=False, stdout=subprocess.DEVNULL)
    head = {
        "source": "seedhammer scripts/gen-signed-by-script.py",
        "node": node,
        "seed": seed,
        "core": "whether Bitcoin Core calls the input finished",
        "says": "what the input says without the script it spends",
        "not_all": "the hash types other than SIGHASH_ALL on its signatures",
    }
    with open(out, "w") as f:
        f.write("{" + json.dumps(head, indent=1)[1:-2] + ',\n "vectors": [\n')
        f.write(",\n".join("  " + json.dumps(r) for r in rows) + "\n ]\n}\n")
    inputs = [i for r in rows for i in r["inputs"]]
    print(f"{len(rows)} transactions, {len(inputs)} inputs, {sum(i['core'] for i in inputs)} finished")


if __name__ == "__main__":
    if len(sys.argv) != 5:
        sys.exit(__doc__)
    main(sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), sys.argv[4])
