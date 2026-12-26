#!/usr/bin/env python3
"""Make random multisig wallet files as Coldcard, BlueWallet, Sparrow and Nunchuk
write them, and let Bitcoin Core give the addresses of each wallet.

The four writers, each followed line by line:

  coldcard    firmware shared/multisig.py, render_export
  bluewallet  class/wallets/multisig-hd-wallet.ts, getSecret
  sparrow     io/ColdcardMultisig.java, exportWallet
  nunchuk     libnunchuk src/utils/multisigconfig.hpp, GetMultisigConfig

The wallets have the three script forms, 1 to 20 keys, one path or many, and
persons who hold several keys. Then some files are spoiled: two paths swapped, a
wrong fingerprint, one key twice, or a line cut.

A line of the output, separated by tabs:

  kind     the writer, the form this device refuses by rule, or the fault
  expect   read, refused, or fault (refused, or read as the same wallet)
  file     the file, with \\n for each new line
  origins  fingerprint:path of each key, separated by commas, as the right file
           of the wallet has them
  addrs    receive 0 and 1, change 0 and 1, by Core

Keys come from the seed of the run and hold nothing; signet.

Usage: scripts/gen-wallet-files.py <new-empty-datadir> <files> <faulty> <seed> <out.tsv>
Needs bitcoind (31.1) on PATH. RPCPORT in the environment sets the port.
"""

import base64
import hashlib
import importlib.util
import os
import random
import subprocess
import sys
import time

here = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("samekey", os.path.join(here, "gen-same-key.py"))
samekey = importlib.util.module_from_spec(spec)
sys.dont_write_bytecode = True
spec.loader.exec_module(samekey)

HARD = samekey.HARD
P2SH, P2SH_P2WSH, P2WSH = "p2sh", "p2sh-p2wsh", "p2wsh"
WRITERS = ["coldcard", "bluewallet", "sparrow", "nunchuk"]


class Signet(samekey.Core):
    def __init__(self, datadir):
        os.makedirs(datadir)
        self.p = subprocess.Popen(
            ["bitcoind", "-signet", f"-datadir={datadir}", f"-rpcport={samekey.RPCPORT}", "-server=1",
             "-listen=0", "-connect=0", "-dnsseed=0", "-rpcuser=u", "-rpcpassword=p",
             "-disablewallet=1", "-printtoconsole=0"])
        self.auth = "Basic " + base64.b64encode(b"u:p").decode()
        self.conn = None
        for _ in range(600):
            try:
                self.version = self("getnetworkinfo")["subversion"]
                return
            except Exception:
                self.conn = None
                time.sleep(0.1)
        sys.exit("bitcoind did not start")


class Person:
    def __init__(self, r):
        self.root = samekey.Node(r.randrange(1, samekey.N), r.randbytes(32))
        self.fp = hashlib.new("ripemd160", hashlib.sha256(self.root.pub).digest()).digest()[:4].hex()

    def at(self, path):
        node = self.root
        for i in path:
            node = node.child(i)
        return node.tpub


class Seat:
    def __init__(self, fp, path, xpub):
        self.fp, self.path, self.xpub = fp, list(path), xpub


def h(i):
    return i + HARD


def text(path, mark):
    return "m" + "".join("/" + (f"{i - HARD}{mark}" if i >= HARD else str(i)) for i in path)


def usual_path(form, account):
    if form == P2WSH:
        return [h(48), h(1), h(account), h(2)]
    if form == P2SH_P2WSH:
        return [h(48), h(1), h(account), h(1)]
    return [h(45)] if account == 0 else [h(45), account - 1]


def other_path(r, form, account):
    """A path no program offers: one step, or a longer one. P2SH stays under 45h
    except where it is meant not to."""
    if form == P2SH:
        return [h(45), h(1), h(account)]
    if r.random() < 0.4:
        return [h(account + 100)]
    return usual_path(form, account) + [r.randrange(4)]


def draw_wallet(r, people, form, writer):
    most = 15 if form == P2SH else 20
    n = r.choice([1, 2, 2, 3, 3, 3, 3, 4, 5, 5, 7])
    if r.random() < 0.05:
        n = r.choice([11, 15, most])
    k = r.randrange(1, n + 1)
    one_path = r.random() < 0.4
    if one_path:
        # One path for all: a person each.
        chosen = r.sample(people, n)
        path = usual_path(form, r.choice([0, 0, 0, 1, 5]))
        if r.random() < 0.1:
            path = other_path(r, form, r.randrange(4))
        seats = [Seat(p.fp, path, p.at(path)) for p in chosen]
    else:
        # Many paths, and a person may hold several keys.
        pool = r.sample(people, r.choice([1, 2, 2, n, n]) if n > 1 else 1)
        used, seats = {}, []
        for _ in range(n):
            p = r.choice(pool)
            while True:
                account = r.randrange(max(4, n + 2))
                path = usual_path(form, account)
                if r.random() < 0.12:
                    path = other_path(r, form, account)
                if tuple(path) not in used.setdefault(p.fp, set()):
                    used[p.fp].add(tuple(path))
                    break
            seats.append(Seat(p.fp, path, p.at(path)))
    return form, k, seats


FORMAT = {
    "coldcard": {P2SH_P2WSH: "P2SH-P2WSH", P2WSH: "P2WSH"},
    "bluewallet": {P2SH: "P2SH", P2SH_P2WSH: "P2SH-P2WSH", P2WSH: "P2WSH"},
    "sparrow": {P2SH: "P2SH", P2SH_P2WSH: "P2WSH-P2SH", P2WSH: "P2WSH"},
    "nunchuk": {P2SH: "P2SH", P2SH_P2WSH: "P2WSH-P2SH", P2WSH: "P2WSH"},
}


def render(writer, wallet, name, pathless=frozenset()):
    """The file of wallet. pathless: the keys that BlueWallet holds without a path
    of their own, which therefore stand at the common one."""
    form, k, seats = wallet
    n = len(seats)
    if writer == "coldcard":
        out = f"# Coldcard Multisig setup file (exported from {seats[0].fp.upper()})\n#\n"
        out += f"Name: {name}\nPolicy: {k} of {n}\n"
        if form != P2SH:
            out += f"Format: {FORMAT[writer][form]}\n"
        last = None
        for s in seats:
            d = text(s.path, "h")
            if d != last:
                out += f"\nDerivation: {d}\n\n"
                last = d
            out += f"{s.fp.upper()}: {s.xpub}\n"
        return out
    if writer == "bluewallet":
        own = [None if i in pathless else text(s.path, "'") for i, s in enumerate(seats)]
        common = next((text(s.path, "'") for i, s in enumerate(seats) if i in pathless),
                      text(seats[0].path, "'"))
        out = "# BlueWallet Multisig setup file\n"
        out += "# this file contains only public keys and is safe to\n# distribute among cosigners\n#\n"
        out += f"Name: {name}\nPolicy: {k} of {n}\n"
        distinct = {p for p in own if p} | {common}
        printed = False
        if len(distinct) == 1:
            out += f"Derivation: {common}\n"
            printed = True
        if len([p for p in own if p]) != n and not printed:
            out += f"Derivation: {common}\n"
            printed = True
        out += f"Format: {FORMAT[writer][form]}\n\n"
        for i, s in enumerate(seats):
            if own[i] and ((printed and own[i] != common) or not printed):
                out += f"# derivation: {own[i]}\n"
            out += f"{s.fp.upper()}: {s.xpub}\n\n"
        return out
    if writer == "sparrow":
        many = len({text(s.path, "'") for s in seats}) > 1
        out = "# Coldcard Multisig setup file (created by Sparrow)\n#\n"
        out += f"Name: {name}\nPolicy: {k} of {n}\n"
        if not many:
            out += f"Derivation: {text(seats[0].path, chr(39))}\n"
        out += f"Format: {FORMAT[writer][form]}\n\n"
        for s in seats:
            if many:
                out += f"Derivation: {text(s.path, chr(39))}\n"
            out += f"{s.fp.upper()}: {s.xpub}\n"
            if many:
                out += "\n"
        return out
    out = "# Exported from Nunchuk\n"
    out += f"Name: {name}\nPolicy: {k} of {n}\nFormat: {FORMAT[writer][form]}\n\n"
    for s in seats:
        out += f"Derivation: {text(s.path, chr(39))}\n{s.fp}: {s.xpub}\n\n"
    return out


def addresses(core, wallet):
    form, k, seats = wallet
    inner = f"sortedmulti({k}," + ",".join(s.xpub + "/<0;1>/*" for s in seats) + ")"
    desc = {P2SH: "sh(%s)", P2SH_P2WSH: "sh(wsh(%s))", P2WSH: "wsh(%s)"}[form] % inner
    got = core("deriveaddresses", samekey.checksum(desc), [0, 1])
    return got[0] + got[1]


def doubtful(wallet, pathless):
    """Whether a key without a comment follows one whose comment differs from the
    common path."""
    seats = wallet[2]
    common = seats[min(pathless)].path
    other = False
    for i, s in enumerate(seats):
        if i in pathless:
            if other:
                return True
        elif s.path != common:
            other = True
    return False


def draw_file(r, people, writer):
    """(kind, expect, wallet, file)"""
    form = r.choice([P2SH, P2SH_P2WSH, P2WSH])
    wallet = draw_wallet(r, people, form, writer)
    name = r.choice(["w", "My wallet", "2 of 3: savings", "Familie Zuhause"])
    seats = wallet[2]
    if writer == "coldcard" and form == P2SH:
        # Coldcard names no format, and only BIP 45 paths are read so.
        if r.random() < 0.1:
            moved = []
            for i, s in enumerate(seats):
                p = next(p for p in people if p.fp == s.fp)
                path = [h(44), h(1), h(i)]
                moved.append(Seat(p.fp, path, p.at(path)))
            wallet = (form, wallet[1], moved)
            return "coldcard-p2sh-not-bip45", "refused", wallet, render(writer, wallet, name)
    if writer == "bluewallet" and r.random() < 0.25:
        # Some keys taken at the common path, the others at their own.
        common = usual_path(form, 0)
        n = len(seats)
        if n > 1:
            pathless = frozenset(r.sample(range(n), r.randrange(1, n)))
            moved = []
            for i, s in enumerate(seats):
                p = next(p for p in people if p.fp == s.fp)
                path = common if i in pathless else usual_path(form, i + 1)
                moved.append(Seat(p.fp, path, p.at(path)))
            if len({(s.fp, tuple(s.path)) for s in moved}) == n:
                wallet = (form, wallet[1], moved)
                body = render(writer, wallet, name, pathless)
                if doubtful(wallet, pathless):
                    return "bluewallet-comment-in-doubt", "refused", wallet, body
                return writer, "read", wallet, body
    return writer, "read", wallet, render(writer, wallet, name)


def spoil(r, writer, wallet, name="w"):
    """(kind, file) of a spoiled file of wallet."""
    form, k, seats = wallet
    seats = [Seat(s.fp, s.path, s.xpub) for s in seats]
    how = r.choice(["swapped-paths", "wrong-fingerprint", "same-key", "cut-line", "cut-line"])
    if how == "swapped-paths":
        pairs = [(i, j) for i in range(len(seats)) for j in range(i + 1, len(seats))
                 if seats[i].path != seats[j].path]
        if not pairs:
            return None
        i, j = r.choice(pairs)
        seats[i].path, seats[j].path = seats[j].path, seats[i].path
        return how, render(writer, (form, k, seats), name)
    if how == "wrong-fingerprint":
        i = r.randrange(len(seats))
        others = [s.fp for s in seats if s.fp != seats[i].fp]
        seats[i].fp = r.choice(others + [r.randbytes(4).hex(), "00000000"])
        return how, render(writer, (form, k, seats), name)
    if how == "same-key":
        if len(seats) < 2:
            return None
        i, j = r.sample(range(len(seats)), 2)
        if r.random() < 0.5:  # the whole key, path and fingerprint
            seats[j] = seats[i]
        else:  # the xpub under another name
            seats[j] = Seat(seats[j].fp, seats[j].path, seats[i].xpub)
        return how, render(writer, (form, k, seats), name)
    lines = render(writer, wallet, name).split("\n")
    filled = [i for i, line in enumerate(lines) if line]
    del lines[r.choice(filled)]
    return how, "\n".join(lines)


def main():
    if len(sys.argv) != 6:
        sys.exit(__doc__)
    datadir, files, faulty = sys.argv[1], int(sys.argv[2]), int(sys.argv[3])
    seed, out = int(sys.argv[4]), sys.argv[5]
    r = random.Random(seed)
    core = Signet(datadir)
    rows = []
    try:
        people = [Person(r) for _ in range(24)]
        good = []
        # files counts the ones to be read; the forms refused by rule come on top.
        while len(good) < files:
            writer = WRITERS[len(good) % len(WRITERS)]
            kind, expect, wallet, body = draw_file(r, people, writer)
            if expect == "read":
                good.append((writer, wallet))
            rows.append((kind, expect, body, wallet, addresses(core, wallet)))
        done = 0
        while done < faulty:
            writer, wallet = r.choice(good)
            got = spoil(r, writer, wallet)
            if got is None:
                continue
            done += 1
            kind, body = got
            rows.append((kind, "fault", body, wallet, addresses(core, wallet)))
        version = core.version
    finally:
        core.stop()
    with open(out, "w") as f:
        f.write(f"# scripts/gen-wallet-files.py <datadir> {files} {faulty} {seed}; Core {version}\n")
        for kind, expect, body, wallet, addrs in rows:
            body = body.replace("\n", "\\n")
            origins = ",".join(f"{s.fp}:{text(s.path, 'h')}" for s in wallet[2])
            f.write("\t".join([kind, expect, body, origins, " ".join(addrs)]) + "\n")
    print(f"{len(rows)} files written to {out}")


if __name__ == "__main__":
    main()
