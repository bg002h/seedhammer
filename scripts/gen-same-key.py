#!/usr/bin/env python3
"""Make random wallets and let Bitcoin Core say which of their seats give one
public key at one chain and address index.

A seat is an extended key and the steps written below it. Seats are drawn from few
keys and few steps, from keys made out of each other, and by changing a part of
another seat, so that about half of the wallets have such a pair.

Core judges everything. It splits the wallet into its chains (`getdescriptorinfo`,
multipath_expansion), so which alternatives belong together is Core's answer, and
it derives the key of each seat (`deriveaddresses` of pkh() over that one key).
Steps that are hardened below an xpub are judged with the private key, which only
this script has.

A line of the output, separated by tabs:

  kind     card (steps as a wallet card writes them: <a;b;...>/* or /*) or
           descriptor (steps as the scan door reads them)
  verdict  the first pair of seats with one key, "0,2", or "-"
  hidden   pairs that share a key which nobody can see without the private key: a
           hardened step stands between the two xpubs; or "-"
  seats    one field each

A descriptor seat without steps stands for <0;1>/*, as this device reads it.

Keys come from the seed of the run and hold nothing; regtest.

Usage: scripts/gen-same-key.py <new-empty-datadir> <count> <seed> <out.tsv>
Needs bitcoind (31.1) on PATH. RPCPORT in the environment sets the port.
"""

import base64
import hashlib
import hmac
import http.client
import itertools
import json
import os
import random
import subprocess
import sys
import time

RPCPORT = int(os.environ.get("RPCPORT", "28973"))
P = 2**256 - 2**32 - 977
N = 0xFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFEBAAEDCE6AF48A03BBFD25E8CD0364141
G = (0x79BE667EF9DCBBAC55A06295CE870B07029BFCDB2DCE28D959F2815B16F81798,
     0x483ADA7726A3C4655DA4FBFC0E1108A8FD17B448A68554199C47D08FFB10D4B8)
HARD = 2**31
STEPS = [0, 0, 0, 1, 1, 2, 3, 5, 7, 12, HARD - 1]


def add(a, b):
    if a is None:
        return b
    if b is None:
        return a
    if a[0] == b[0]:
        if (a[1] + b[1]) % P == 0:
            return None
        m = 3 * a[0] * a[0] * pow(2 * a[1], -1, P) % P
    else:
        m = (b[1] - a[1]) * pow(b[0] - a[0], -1, P) % P
    x = (m * m - a[0] - b[0]) % P
    return x, (m * (a[0] - x) - a[1]) % P


def public(k):
    r, q = None, G
    while k:
        if k & 1:
            r = add(r, q)
        q = add(q, q)
        k >>= 1
    return bytes([2 + (r[1] & 1)]) + r[0].to_bytes(32, "big")


def base58check(b):
    b += hashlib.sha256(hashlib.sha256(b).digest()).digest()[:4]
    n, s = int.from_bytes(b, "big"), ""
    while n:
        n, r = divmod(n, 58)
        s = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"[r] + s
    return s


class Node:
    """A BIP 32 extended private key. Children are kept, since drawing repeats them."""

    def __init__(self, k, c, depth=0, parent=bytes(4), number=0):
        self.k, self.c, self.children = k, c, {}
        self.pub = public(k)
        head = bytes([depth]) + parent + number.to_bytes(4, "big") + c
        self.depth = depth
        self.tpub = base58check(bytes.fromhex("043587cf") + head + self.pub)
        self.tprv = base58check(bytes.fromhex("04358394") + head + b"\0" + k.to_bytes(32, "big"))

    def child(self, i):
        if i not in self.children:
            data = b"\0" + self.k.to_bytes(32, "big") if i >= HARD else self.pub
            h = hmac.new(self.c, data + i.to_bytes(4, "big"), hashlib.sha512).digest()
            parent = hashlib.new("ripemd160", hashlib.sha256(self.pub).digest()).digest()[:4]
            self.children[i] = Node((int.from_bytes(h[:32], "big") + self.k) % N, h[32:],
                                    self.depth + 1, parent, i)
        return self.children[i]


CHARSET = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"
INPUTS = ("0123456789()[],'/*abcdefgh@:$%{}IJKLMNOPQRSTUVWXYZ&+-.;<=>?!^_|~"
          "ijklmnopqrstuvwxyzABCDEFGH`#\"\\ ")


def checksum(desc):
    """The checksum of BIP 380."""
    def polymod(c, v):
        c0 = c >> 35
        c = ((c & 0x7FFFFFFFF) << 5) ^ v
        for i, g in enumerate([0xF5DEE51989, 0xA9FDCA3312, 0x1BAB10E32D, 0x3706B1677A, 0x644D626FFD]):
            c ^= g if c0 >> i & 1 else 0
        return c

    c, cls, count = 1, 0, 0
    for ch in desc:
        pos = INPUTS.index(ch)
        c = polymod(c, pos & 31)
        cls = cls * 3 + (pos >> 5)
        count += 1
        if count == 3:
            c, cls, count = polymod(c, cls), 0, 0
    if count:
        c = polymod(c, cls)
    for _ in range(8):
        c = polymod(c, 0)
    c ^= 1
    return desc + "#" + "".join(CHARSET[c >> 5 * (7 - j) & 31] for j in range(8))


class Core:
    def __init__(self, datadir):
        os.makedirs(datadir)
        self.p = subprocess.Popen(
            ["bitcoind", "-regtest", f"-datadir={datadir}", f"-rpcport={RPCPORT}", "-server=1",
             "-listen=0", "-connect=0", "-dnsseed=0", "-rpcuser=u", "-rpcpassword=p",
             "-disablewallet=1", "-printtoconsole=0"])
        self.auth = "Basic " + base64.b64encode(b"u:p").decode()
        self.conn = None
        for _ in range(200):
            try:
                self.version = self("getnetworkinfo")["subversion"]
                return
            except Exception:
                self.conn = None
                time.sleep(0.1)
        sys.exit("bitcoind did not start")

    def __call__(self, method, *params):
        if self.conn is None:
            self.conn = http.client.HTTPConnection("127.0.0.1", RPCPORT, timeout=60)
        self.conn.request("POST", "/", json.dumps({"method": method, "params": params}),
                          {"Authorization": self.auth})
        r = json.loads(self.conn.getresponse().read())
        if r["error"]:
            raise RuntimeError(f"{method} {params}: {r['error']}")
        return r["result"]

    def stop(self):
        self("stop")
        self.p.wait()


def text(i):
    return f"{i - HARD}h" if i >= HARD else str(i)


class Seat:
    """node, and per element of the path: a child number, a list of them, or "*", "*h"."""

    def __init__(self, node, path):
        self.node, self.path = node, path

    def below(self):
        return "".join("/" + (e if isinstance(e, str) else
                              "<" + ";".join(map(text, e)) + ">" if isinstance(e, list) else text(e))
                       for e in self.path)

    def at(self, chain):
        return [e[chain] if isinstance(e, list) else e for e in self.path]


def draw_step(r, hard=0.0):
    i = r.choice(STEPS) if r.random() < 0.9 else r.randrange(HARD)
    return i + HARD if r.random() < hard else i


def draw_tuple(r, count, hard, rising):
    out = []
    while len(out) < count:
        i = draw_step(r, hard)
        if i not in out:
            out.append(i)
    return sorted(out) if rising else out


def draw_seat(r, accounts, kind, count):
    node = accounts[0] if r.random() < 0.75 else r.choice(accounts)
    for _ in range(r.choice([0, 0, 0, 1, 1, 2])):
        node = node.child(draw_step(r, 0.08))
    if kind == "card":
        path = [draw_tuple(r, count, 0.06, False)] if count and r.random() < 0.8 else []
        return Seat(node, path + ["*h" if r.random() < 0.04 else "*"])
    path = [draw_step(r, 0.03) for _ in range(r.choice([0, 0, 0, 1, 1, 2]))]
    if r.random() < 0.7:
        path.insert(r.randrange(len(path) + 1), draw_tuple(r, 2, 0, True))
    if r.random() < 0.85 or not path:
        path.append("*")
    return Seat(node, path)


def vary(r, seat, accounts, kind, count):
    """Another seat, made by changing a part of seat."""
    path = [list(e) if isinstance(e, list) else e for e in seat.path]
    tuples = [i for i, e in enumerate(path) if isinstance(e, list)]
    how = r.randrange(6)
    if how == 0:  # the same key and steps
        return Seat(seat.node, path)
    if how == 1 and tuples:  # one alternative kept, the others drawn anew
        e = path[tuples[0]]
        keep = r.randrange(len(e))
        while True:
            new = draw_tuple(r, len(e), 0.03 if kind == "card" else 0, kind != "card")
            new[keep] = e[keep]
            if len(set(new)) == len(new) and (kind == "card" or new == sorted(new)):
                path[tuples[0]] = new
                return Seat(seat.node, path)
    # An xpub without any step is left out: Core takes the key itself there.
    if how == 2 and tuples and tuples[0] == 0 and len(path) > 1:  # one alternative goes into the xpub
        return Seat(seat.node.child(r.choice(path[0])), path[1:])
    if how == 3 and tuples:  # the alternatives in another order
        if kind == "card":
            r.shuffle(path[tuples[0]])
        else:  # one of them alone
            path[tuples[0]] = r.choice(path[tuples[0]])
        return Seat(seat.node, path)
    if how == 4 and kind != "card" and isinstance(path[0], int) and len(path) > 1:  # a fixed step goes into the xpub
        return Seat(seat.node.child(path[0]), path[1:])
    if how == 5 and kind != "card" and path[-1] == "*":  # an index in place of the wildcard
        path[-1] = r.choice(STEPS)
        return Seat(seat.node, path)
    return draw_seat(r, accounts, kind, count)


def expansions(core, seats, private):
    """The key of each seat on each chain, as Core splits the wallet."""
    wallet = "wsh(multi(1," + ",".join(s.node.tprv + s.below() for s in seats) + "))"
    info = core("getdescriptorinfo", wallet)
    for one in info.get("multipath_expansion", [info["descriptor"]]):
        keys = one.split("#")[0][len("wsh(multi(1,"):-2].split(",")
        yield [private[k.split("/")[0]] + k[k.find("/"):] if "/" in k else private[k] for k in keys]


def judge(core, seats, cache):
    """The pairs that share a key by Core, each with the chains where they do."""
    private = {s.node.tpub: s.node.tprv for s in seats}
    indexes = {0, 1, 2, 3} | {e for s in seats for c in (0, 1) for e in s.at(c)[-1:] if isinstance(e, int) and e < HARD}
    pairs = {}
    for chain, keys in enumerate(expansions(core, seats, private)):
        found = []
        for k in keys:
            got = {}
            for i in indexes:
                if (k, i) not in cache:
                    desc = checksum(f"pkh({k})")
                    args = [[i, i]] if "*" in k else []
                    cache[k, i] = core("deriveaddresses", desc, *args)[0]
                got[i] = cache[k, i]
            found.append(got)
        for a, b in itertools.combinations(range(len(seats)), 2):
            if any(found[a][i] == found[b][i] for i in indexes):
                pairs.setdefault((a, b), []).append(chain)
    return pairs


def is_hidden(a, b, chains):
    """Whether a hardened step stands between the two xpubs on each chain of the pair."""
    if a.node.tpub == b.node.tpub:
        return False
    if len(a.path) < len(b.path):
        a, b = b, a
    more = len(a.path) - len(b.path)
    return all(any(isinstance(e, str) or e >= HARD for e in a.at(c)[:more]) for c in chains)


def main():
    if len(sys.argv) != 5:
        sys.exit(__doc__)
    datadir, count, seed, out = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), sys.argv[4]
    r = random.Random(seed)
    core = Core(datadir)
    root = Node(r.randrange(1, N), r.randbytes(32))
    accounts = [root.child(HARD + 48).child(HARD + 1).child(HARD + a) for a in range(3)]
    tally, cache = {}, {}
    try:
        with open(out, "w") as f:
            f.write(f"# scripts/gen-same-key.py, seed {seed}, judged by {core.version}\n")
            for n in range(count):
                kind = "card" if n % 5 < 3 else "descriptor"
                alternatives = r.choice([0, 2, 2, 2, 3, 3, 4, 9]) if kind == "card" else 2
                seats = [draw_seat(r, accounts, kind, alternatives)]
                for _ in range(r.choice([1, 1, 1, 2, 3, 4])):
                    seats.append(vary(r, r.choice(seats), accounts, kind, alternatives)
                                 if r.random() < 0.6 else draw_seat(r, accounts, kind, alternatives))
                r.shuffle(seats)
                pairs = judge(core, seats, cache)
                hidden = [p for p, c in sorted(pairs.items()) if is_hidden(seats[p[0]], seats[p[1]], c)]
                seen = [p for p in sorted(pairs) if p not in hidden]
                fields = [kind, "%d,%d" % seen[0] if seen else "-",
                          " ".join("%d,%d" % p for p in hidden) or "-"]
                for s in seats:
                    below = s.below()
                    if kind == "descriptor" and below == "/<0;1>/*" and r.random() < 0.5:
                        below = ""
                    fields.append(s.node.tpub + below)
                f.write("\t".join(fields) + "\n")
                k = kind, "one key" if seen else "one key, hidden" if hidden else "all keys differ"
                tally[k] = tally.get(k, 0) + 1
    finally:
        core.stop()
    for k, v in sorted(tally.items()):
        print(*k, v)


# scripts/gen-wallet-files.py takes its keys and its Core from this file.
if __name__ == "__main__":
    main()
