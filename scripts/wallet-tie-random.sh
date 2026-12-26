#!/usr/bin/env bash
# Judge the device's word on random sets of key cards by md, and its addresses by
# Bitcoin Core.
#
#   MD=<md binary> scripts/wallet-tie-random.sh fixture
#       writes gui/testdata/wallet_tie_random.tsv, which TestWalletTieRandomSets reads
#   MD=<md binary> [CORE="bitcoin-cli -regtest ..."] scripts/wallet-tie-random.sh SETS [SEED]
#       a run of that many sets; with CORE each address that the device shows is
#       also derived by Bitcoin Core from md's descriptor
#
# md must be the build that the firmware's key cards are made for. What this does
# not cover: the screens themselves, and cards that do not decode.
set -euo pipefail
cd "$(dirname "$0")/.."
md=$(command -v "${MD:?set MD to the md binary}")
run() { go test ./gui -count=1 -timeout 60m -run '^TestWalletTieRandomSets$' -v -args -tie-md "$md" "$@"; }
if [ "${1:-}" = fixture ]; then
  run -tie-write "$PWD/gui/testdata/wallet_tie_random.tsv"
else
  run -tie-sets "${1:?number of sets}" -tie-seed "${2:-1}" ${CORE:+-tie-core "$CORE"}
fi
