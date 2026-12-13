#!/bin/bash
# Regenerates the vendor directory and applies the patches of
# contrib/vendor-patches (fixes of the vendored modules not yet
# available upstream). Run with `make vendor`.
set -euo pipefail

cd "$(dirname "$0")/.."
go mod vendor
for p in contrib/vendor-patches/*.patch; do
  [ -e "$p" ] || continue
  echo "Applying $p"
  patch -p1 --no-backup-if-mismatch < "$p"
done
