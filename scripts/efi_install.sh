#!/bin/bash
# Puts a whole OpenCore (EFI/OC and EFI/BOOT/BOOTx64.efi) on another EFI
# partition. What was there is saved first, new files are copied and compared
# next to it, and only then swapped in; a failed swap puts the old ones back.
# Nothing else on the partition is touched, EFI/Microsoft included.
# args: device source backupdir uid [mountpoint-for-tests]
set -u
DEV="${1:?}"; SRC="${2:?}"; KEEP="${3:?}"; OWNER="${4:?}"; MP="${5:-}"; WE=0; STATE=prep
mp() { diskutil info "$DEV" | awk -F': *' '/Mount Point/{print $2}'; }
if [ -z "$MP" ]; then
  MP="$(mp)"
  if [ -z "$MP" ]; then diskutil mount "$DEV" >/dev/null 2>&1 || { echo "ERR mount"; exit 10; }; WE=1; MP="$(mp)"; fi
fi
[ -n "$MP" ] || { echo "ERR mount"; exit 10; }
E="$MP/EFI"; ITEMS=(OC BOOT/BOOTx64.efi); DONE=()
zap() { rm -rf "${E:?}/${1:?}"; }
fin() {
  if [ "$STATE" = swap ]; then
    for r in ${DONE[@]+"${DONE[@]}"}; do
      zap "$r"
      if [ -e "$E/$r.hfold" ]; then mv "$E/$r.hfold" "$E/$r"; fi
    done
    echo "ROLLED BACK"
  fi
  for r in "${ITEMS[@]}"; do zap "$r.hfnew"; done
  [ -d "$KEEP" ] && chown -R "$OWNER" "$KEEP"
  sync
  [ "$WE" = 1 ] && diskutil unmount "$DEV" >/dev/null 2>&1
  return 0
}
trap fin EXIT
trap 'exit 20' INT TERM HUP
[ -f "$SRC/OC/config.plist" ] && [ -f "$SRC/OC/OpenCore.efi" ] && [ -f "$SRC/BOOT/BOOTx64.efi" ] || { echo "ERR source"; exit 11; }
export COPYFILE_DISABLE=1
for r in "${ITEMS[@]}"; do
  # A leftover of an interrupted swap is the original; put it back first.
  if [ -e "$E/$r.hfold" ]; then
    if [ -e "$E/$r" ]; then zap "$r.hfold"; else mv "$E/$r.hfold" "$E/$r"; fi
  fi
  [ -e "$E/$r" ] || continue
  mkdir -p "$(dirname "$KEEP/$r")" && cp -R "$E/$r" "$KEEP/$r" && diff -r "$E/$r" "$KEEP/$r" >/dev/null || { echo "ERR backup $r"; exit 12; }
done
NEED=0
for r in "${ITEMS[@]}"; do
  zap "$r.hfnew"
  k=$(du -sk "$SRC/$r" | awk '{print $1}'); NEED=$((NEED + ${k:-0}))
done
FREE=$(df -Pk "$MP" | awk 'NR==2{print $4}')
[ "$FREE" -gt $((NEED + 2048)) ] || { echo "ERR space need=${NEED}K free=${FREE}K"; exit 16; }
for r in "${ITEMS[@]}"; do
  mkdir -p "$(dirname "$E/$r")"
  cp -R "$SRC/$r" "$E/$r.hfnew" || { echo "ERR copy $r"; exit 13; }
  find "$E/$r.hfnew" -name '._*' -delete
  diff -r "$SRC/$r" "$E/$r.hfnew" >/dev/null || { echo "ERR verify $r"; exit 17; }
done
sync; STATE=swap
for r in "${ITEMS[@]}"; do
  if [ -e "$E/$r" ]; then mv "$E/$r" "$E/$r.hfold" || { echo "ERR swap $r"; exit 18; }; fi
  DONE+=("$r")
  mv "$E/$r.hfnew" "$E/$r" || { echo "ERR swap $r"; exit 18; }
done
STATE=done
for r in "${ITEMS[@]}"; do zap "$r.hfold"; done
echo OK
