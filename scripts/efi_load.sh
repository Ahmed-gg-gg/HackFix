#!/bin/bash
# Mounts an EFI partition, copies EFI/OC to a private folder, unmounts again.
# args: device outdir uid [mountpoint-for-tests]
set -u
DEV="${1:?}"; OUT="${2:?}"; OWNER="${3:?}"; MP="${4:-}"; WE=0
mp() { diskutil info "$DEV" | awk -F': *' '/Mount Point/{print $2}'; }
if [ -z "$MP" ]; then
  MP="$(mp)"
  if [ -z "$MP" ]; then diskutil mount "$DEV" >/dev/null 2>&1 || { echo "ERR mount"; exit 10; }; WE=1; MP="$(mp)"; fi
fi
fin() { [ "$WE" = 1 ] && diskutil unmount "$DEV" >/dev/null 2>&1; return 0; }
trap fin EXIT
[ -n "$MP" ] || { echo "ERR mount"; exit 10; }
[ -f "$MP/EFI/OC/config.plist" ] || { echo "ERR no-opencore"; exit 11; }
export COPYFILE_DISABLE=1
mkdir -p "$OUT" && cp -R "$MP/EFI/OC" "$OUT/OC" || { echo "ERR copy"; exit 12; }
[ -f "$MP/EFI/BOOT/BOOTx64.efi" ] && mkdir -p "$OUT/BOOT" && cp "$MP/EFI/BOOT/BOOTx64.efi" "$OUT/BOOT/BOOTx64.efi"
LOG="$(ls "$MP"/opencore-*.txt 2>/dev/null | tail -1)" # the date is in the name
[ -n "$LOG" ] && cp "$LOG" "$OUT/oc.log"
find "$OUT/OC" -name '._*' -delete
chown -R "$OWNER" "$OUT"
chmod -R u+rwX "$OUT"
echo OK
