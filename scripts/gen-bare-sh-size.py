#!/usr/bin/env python3
"""Spend bare sh() scripts of about 520 bytes on Bitcoin Core's regtest and write
down which ones it lets through: the script is one stack element there, and an
element holds at most 520 bytes.

The scripts are or_i(multi(2,<n keys>),and_v(v:<lock>,...,<hash>)), spent by the
hash's preimage, so that no signature is needed.

A line of the output, separated by tabs: the number of keys, the locks
("older(100) after(300)"), the hash, the size of the script, and "spent" or Core's
refusal.

The keys are the points 1*G, 2*G, ... and the preimage is 32 zero bytes: nothing
here is worth anything.

Usage: scripts/gen-bare-sh-size.py <new-empty-datadir> <count> <seed> <out.tsv>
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
import time

RPCPORT = int(os.environ.get("RPCPORT", "28983"))
P = 2**256 - 2**32 - 977
G = (0x79BE667EF9DCBBAC55A06295CE870B07029BFCDB2DCE28D959F2815B16F81798,
     0x483ADA7726A3C4655DA4FBFC0E1108A8FD17B448A68554199C47D08FFB10D4B8)
PREIMAGE = bytes(32)


def points(n):
    out, a = [], G
    for _ in range(n):
        out.append(bytes([2 + (a[1] & 1)]) + a[0].to_bytes(32, "big"))
        if a == G:
            m = 3 * a[0] * a[0] * pow(2 * a[1], -1, P) % P
        else:
            m = (G[1] - a[1]) * pow(G[0] - a[0], -1, P) % P
        x = (m * m - a[0] - G[0]) % P
        a = x, (m * (a[0] - x) - a[1]) % P
    return out


KEYS = points(15)


def sha256(b):
    return hashlib.sha256(b).digest()


def hash160(b):
    return hashlib.new("ripemd160", sha256(b)).digest()


HASHES = {
    "sha256": (0xA8, sha256),
    "hash256": (0xAA, lambda b: sha256(sha256(b))),
    "hash160": (0xA9, hash160),
    "ripemd160": (0xA6, lambda b: hashlib.new("ripemd160", b).digest()),
}


def push(b):
    if len(b) < 0x4C:
        return bytes([len(b)]) + b
    if len(b) < 0x100:
        return bytes([0x4C, len(b)]) + b
    return b"\x4d" + len(b).to_bytes(2, "little") + b


def number(n):
    return bytes([0x50 + n]) if n <= 16 else push(n.to_bytes(n.bit_length() // 8 + 1, "little"))


def script(keys, locks, kind):
    op, digest = HASHES[kind]
    s = b"\x63\x52" + b"".join(map(push, KEYS[:keys])) + number(keys) + b"\xae\x67"
    for name, n in locks:
        s += number(n) + (b"\xb2" if name == "older" else b"\xb1") + b"\x69"
    return s + b"\x82\x01\x20\x88" + bytes([op]) + push(digest(PREIMAGE)) + b"\x87\x68"


class Core:
    def __init__(self, datadir):
        os.makedirs(datadir)
        self.p = subprocess.Popen(
            ["bitcoind", "-regtest", f"-datadir={datadir}", f"-rpcport={RPCPORT}", "-server=1",
             "-listen=0", "-connect=0", "-dnsseed=0", "-rpcuser=u", "-rpcpassword=p",
             # Without this, relay policy answers and not consensus.
             "-acceptnonstdtxn=1", "-disablewallet=1", "-printtoconsole=0"])
        self.auth = "Basic " + base64.b64encode(b"u:p").decode()
        for _ in range(200):
            try:
                self.version = self("getnetworkinfo")["subversion"]
                return
            except Exception:
                time.sleep(0.1)
        sys.exit("bitcoind did not start")

    def __call__(self, method, *params):
        conn = http.client.HTTPConnection("127.0.0.1", RPCPORT, timeout=60)
        conn.request("POST", "/", json.dumps({"method": method, "params": params}),
                     {"Authorization": self.auth})
        r = json.loads(conn.getresponse().read())
        if r["error"]:
            raise RuntimeError(f"{method}: {r['error']}")
        return r["result"]


def spend(txid, vout, value, redeem, locks):
    older = [n for name, n in locks if name == "older"]
    after = [n for name, n in locks if name == "after"]
    sig = push(PREIMAGE) + b"\x00" + push(redeem)
    size = bytes([len(sig)]) if len(sig) < 0xFD else b"\xfd" + len(sig).to_bytes(2, "little")
    out = b"\x51\x20" + KEYS[0][1:]
    return (b"\x02\0\0\0\x01" + bytes.fromhex(txid)[::-1] + vout.to_bytes(4, "little") + size + sig
            + (max(older) if older else 0xFFFFFFFE).to_bytes(4, "little")
            + b"\x01" + (value - 10000).to_bytes(8, "little") + bytes([len(out)]) + out
            + max(after, default=0).to_bytes(4, "little"))


def main():
    if len(sys.argv) != 5:
        sys.exit(__doc__)
    datadir, count, seed, out = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), sys.argv[4]
    r = random.Random(seed)
    rows, sizes = [], {}
    while len(rows) < count:
        locks = [(r.choice(["older", "after"]), r.choice([r.randint(1, 16), r.randint(17, 127), r.randint(128, 200)]))
                 for _ in range(r.randint(0, 7))]
        row = r.randint(13, 15), locks, r.choice(sorted(HASHES))
        n = len(script(*row))
        # Both sides of the edge, and the edge itself the most.
        if not 500 <= n <= 545 or (n not in (519, 520, 521, 522) and r.random() < 0.8):
            continue
        rows.append(row)
        sizes[n] = sizes.get(n, 0) + 1
    core = Core(datadir)
    try:
        coins = []
        for row in rows:
            block = core("generatetodescriptor", 1, "raw(a914%s87)" % hash160(script(*row)).hex())[0]
            tx = core("getblock", block, 2)["tx"][0]
            coins.append((tx["txid"], 0, round(tx["vout"][0]["value"] * 1e8)))
        core("generatetodescriptor", 250, "raw(51)")
        with open(out, "w") as f:
            f.write(f"# scripts/gen-bare-sh-size.py, seed {seed}, judged by {core.version}\n")
            for row, coin in zip(rows, coins):
                s = script(*row)
                got = core("testmempoolaccept", [spend(*coin, s, row[1]).hex()])[0]
                f.write("\t".join([str(row[0]), " ".join("%s(%d)" % l for l in row[1]) or "-", row[2],
                                   str(len(s)), "spent" if got["allowed"] else got["reject-reason"]]) + "\n")
    finally:
        core("stop")
        core.p.wait()
    print(sorted(sizes.items()))


main()
