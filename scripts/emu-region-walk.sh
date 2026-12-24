#!/usr/bin/env bash
# emu-region-walk.sh -- load and erase the emulator's flash regions, headless.
#
#   scripts/emu-region-walk.sh            # the default build
#   scripts/emu-region-walk.sh refugium   # -tags refugium
#
# It builds cmd/emu to a scratch directory, serves it, and in Playwright's
# Chromium presses the page's own buttons with files from the published test
# vectors (seal/testdata, sysw/testdata; never anyone's funds):
#
#   Load systemwide payload  what `me sysw pack` writes; the device then shows
#                            that file's digest
#   Load sealed region       a MNEMBLOB v2 image as mr-sitting's practice writes
#                            it; the device opens it and starts its first plate
#   Erase sealed region      pressed during that cut; Sealed Payload is gone
#
# and that a wrong file changes nothing. Exit 0 only if every step held.
#
# Needs: go (the repo's toolchain), python3, node, and a Playwright install.
#   PLAYWRIGHT_MODULE, CHROMIUM, PLAYWRIGHT_BROWSERS_PATH: as in
#   emu-refugium-walk.sh.
#
# Not run in CI, which has no browser: CI vets the wasm build and runs
# cmd/emu/region_test.go.
set -euo pipefail

TAGS="${1:-}"
case "$TAGS" in
"" | refugium) ;;
*)
	echo "usage: $0 [refugium]" >&2
	exit 2
	;;
esac

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT="$(mktemp -d)"
trap 'kill "${SERVER:-0}" 2>/dev/null || true; rm -rf "$OUT"' EXIT

cd "$ROOT"
GOOS=js GOARCH=wasm go build -trimpath ${TAGS:+-tags "$TAGS"} -o "$OUT/emu.wasm" ./cmd/emu
cp -f "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$OUT/"
cp cmd/emu/index.html cmd/emu/*.js "$OUT/"

PORT="$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')"
python3 -m http.server "$PORT" --bind 127.0.0.1 --directory "$OUT" >/dev/null 2>&1 &
SERVER=$!
sleep 1

cat >"$OUT/run.cjs" <<'JS'
const fs = require("fs");
const path = require("path");
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || "playwright");
const { ROOT, OUT, PORT } = process.env;

const REGION = 65536;
const vector = (file, name) => {
  const j = JSON.parse(fs.readFileSync(path.join(ROOT, file), "utf8"));
  return (j.vectors || j).find((v) => v.name === name);
};
const write = (name, bytes) => {
  const p = path.join(OUT, name);
  fs.writeFileSync(p, bytes);
  return p;
};

const sealed = vector("seal/testdata/seal_v2_vectors.json", "V2-A");
const image = Buffer.alloc(REGION, 0xff);
Buffer.from(sealed.blob_hex, "hex").copy(image);
const sealedFile = write("refugium-emulator-70000007.bin", image);
const shortFile = write("short.bin", image.subarray(0, REGION - 1));
const longFile = write("long.bin", Buffer.concat([image, Buffer.from([0xff])]));
const sysw = vector("sysw/testdata/sysw_vectors.json", "S-A");
const syswFile = write("payload2.bin", Buffer.from(sysw.blob, "hex"));

// Device coordinates, as in walk_refugium_nfc.js.
const BACK = [453, 70], CONFIRM = [453, 249];
const NEXT = [455, 160], PREVIOUS = [25, 160];
const squash = (s) => String(s).replace(/\s+/g, "").toLowerCase();
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

(async () => {
  const launch = process.env.CHROMIUM ? { executablePath: process.env.CHROMIUM } : {};
  const browser = await chromium.launch(launch);
  const page = await browser.newPage();
  const pageErrors = [];
  page.on("pageerror", (e) => pageErrors.push(e.message));
  page.setDefaultTimeout(30000);

  const screen = () => page.evaluate(() => window.shScreen());
  const tap = async ([x, y], settle = 300) => {
    await page.evaluate(([x, y]) => { window.shTap(x, y); }, [x, y]);
    await sleep(settle);
  };
  const waitFor = async (needle, timeoutMs = 20000) => {
    const deadline = Date.now() + timeoutMs;
    for (;;) {
      const text = await screen();
      if (squash(text).includes(squash(needle))) return text;
      if (Date.now() > deadline) throw new Error(`no ${JSON.stringify(needle)} on the screen; it reads ${JSON.stringify(text)}`);
      await sleep(50);
    }
  };
  const text = (id) => page.locator(id).textContent();
  const must = async (id, want) => {
    const got = await text(id);
    if (got !== want) throw new Error(`${id} reads ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
    console.log(`ok: ${id} reads ${JSON.stringify(got)}`);
  };
  const choose = async (button, file) => {
    const chooser = page.waitForEvent("filechooser");
    await page.getByRole("button", { name: button, exact: true }).click();
    await (await chooser).setFiles(file);
    await sleep(600);
  };
  // Every program on the carousel, from the start screen, once round.
  const programs = async () => {
    const seen = [await screen()];
    for (let i = 0; i < 20; i++) {
      await tap(NEXT, 200);
      const s = await screen();
      if (s === seen[0]) return seen;
      seen.push(s);
    }
    throw new Error("the carousel never came round");
  };
  const offersSealed = (seen) => seen.some((s) => squash(s).startsWith("sealedpayload"));
  // From the boot offer to the start screen.
  const boot = async () => {
    await waitFor("Load it?");
    await tap(BACK, 500);
    await waitFor("Backup Wallet");
  };
  const unlock = async () => {
    await tap(PREVIOUS);
    await waitFor("Sealed Payload");
    await tap(CONFIRM);
    await waitFor("6-word plates password");
    await tap(CONFIRM);
    const words = sealed.password.split(" ");
    for (let i = 0; i < words.length; i++) {
      await waitFor(`Word ${i + 1} of ${words.length}`);
      for (const ch of words[i]) {
        const at = await page.evaluate(async (ch) => (await import("./walk_trace_b.js")).keyPoint(ch), ch);
        await tap(at, 120);
      }
      await tap(CONFIRM, 400);
    }
    await waitFor("Cut this plate", 300000);
    const offer = await screen();
    if (!squash(offer).includes(squash(sealed.titles[0]))) {
      throw new Error(`the first plate is not titled ${sealed.titles[0]}: ${offer}`);
    }
    console.log(`ok: the v2 payload opened: ${JSON.stringify(offer)}`);
  };

  await page.goto(`http://127.0.0.1:${PORT}/index.html`);
  await page.waitForFunction(() => typeof window.shScreen === "function");
  await waitFor("Load it?", 60000);
  await must("#sealed-status", "Sealed region: built-in test payload");
  await must("#sysw-status", "Systemwide region: built-in test payload (records)");
  if (!await page.locator("#payload-hint").isVisible()) throw new Error("the built-in payload's passphrase is not shown");

  // A wrong file: said, and nothing changes. The session goes on.
  for (const file of [shortFile, longFile, syswFile]) {
    await choose("Load sealed region", file);
    await must("#region-refusal", "This file is not a 65536-byte sealed region image; the sealed region is unchanged.");
    await must("#sealed-status", "Sealed region: built-in test payload");
  }
  await choose("Load systemwide payload", sealedFile);
  await must("#region-refusal", "This file is not a systemwide payload written by me sysw pack; the systemwide region is unchanged.");
  await must("#sysw-status", "Systemwide region: built-in test payload (records)");
  await boot();

  // The operator's own systemwide payload, chosen in the middle of a session.
  await choose("Load systemwide payload", syswFile);
  await must("#sysw-status", "Systemwide region: loaded payload2.bin");
  await must("#region-refusal", "");
  await waitFor("Load it?");
  await tap(CONFIRM);
  await waitFor(sysw.digest);
  console.log(`ok: the device shows the file's digest ${sysw.digest}`);

  // The sealed region image; the device boots again.
  await choose("Load sealed region", sealedFile);
  await must("#sealed-status", "Sealed region: loaded refugium-emulator-70000007.bin");
  if (await page.locator("#payload-hint").isVisible()) throw new Error("the page still shows the built-in payload's passphrase");
  await boot();
  await unlock();

  // Into the cut, and erase while it runs.
  await tap(CONFIRM);
  for (let i = 0; !squash(await screen()).includes(squash("Hold button")); i++) {
    if (i > 5) throw new Error(`no engrave screen; it reads ${JSON.stringify(await screen())}`);
    await tap(CONFIRM, 600);
  }
  // A slow pace, so that the cut is still running at the erase.
  await page.evaluate(([x, y]) => { window.shPace(1); window.shPress(x, y); }, CONFIRM);
  await sleep(1500);
  await page.evaluate(([x, y]) => { window.shRelease(x, y); }, CONFIRM);
  await page.waitForFunction(() => window.shToolpath.planSeq() > 0);
  if (!await page.locator("#plate-svg svg").isVisible()) throw new Error("the plate is not drawn");
  console.log("ok: the first plate is drawn beside the screen");
  const cut = async () => {
    const before = await page.evaluate(() => window.shToolpath.path().length);
    await sleep(1500);
    return (await page.evaluate(() => window.shToolpath.path().length)) - before;
  };
  if (await cut() === 0) throw new Error("the cut is not running, so an erase during it proves nothing");
  await page.getByRole("button", { name: "Erase sealed region", exact: true }).click();
  await sleep(600);
  await must("#sealed-status", "Sealed region: blank");
  if (await cut() !== 0) throw new Error("the cut goes on after the restart");
  console.log("ok: the restart ended the running cut");
  if (await page.locator("#plate-svg svg").count() !== 0) throw new Error("the erased payload's plate is still drawn");
  await must("#practice-only", "Practice only: never load, type or scan a real seed or a real payload here. This is a web page, not a SeedHammer.");
  if (!await page.locator("#practice-only").isVisible()) throw new Error("the practice line is not shown");
  await boot();
  let seen = await programs();
  if (offersSealed(seen)) throw new Error("an erased region still offers Sealed Payload");
  console.log(`ok: erased, ${seen.length} programs and no Sealed Payload`);

  // The same file again, as for a second practice payload.
  await choose("Load sealed region", sealedFile);
  await must("#sealed-status", "Sealed region: loaded refugium-emulator-70000007.bin");
  await boot();
  seen = await programs();
  if (!offersSealed(seen)) throw new Error("the loaded region does not offer Sealed Payload");
  console.log(`ok: loaded again, ${seen.length} programs with Sealed Payload`);

  if (pageErrors.length) throw new Error(`page errors: ${pageErrors.join("; ")}`);
  console.log("PASS");
  await browser.close();
})().catch((e) => { console.error("FAIL", e.message); process.exit(1); });
JS

ROOT="$ROOT" OUT="$OUT" PORT="$PORT" node "$OUT/run.cjs"
