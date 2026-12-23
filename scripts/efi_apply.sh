#!/bin/bash
# Installs changed items into EFI/OC. Everything is copied and compared next to
# the original first; originals are only swapped out once every copy is good,
# and are put back if any swap fails. config.plist must be last in the list.
# args: device srcOC listfile expected-config [mountpoint-for-tests]
set -u
DEV="${1:?}"; SRC="${2:?}"; LIST="${3:?}"; EXPECT="${4:?}"; MP="${5:-}"; WE=0; STATE=prep
mp() { diskutil info "$DEV" | awk -F': *' '/Mount Point/{print $2}'; }
if [ -z "$MP" ]; then
  MP="$(mp)"
  if [ -z "$MP" ]; then diskutil mount "$DEV" >/dev/null 2>&1 || { echo "ERR mount"; exit 10; }; WE=1; MP="$(mp)"; fi
fi
[ -n "$MP" ] || { echo "ERR mount"; exit 10; }
OC="$MP/EFI/OC"; ITEMS=(); DONE=()
# Removes one item inside EFI/OC; stops with an error if either part is empty.
zap() { rm -rf "${OC:?}/${1:?}"; }
while IFS= read -r l; do
  [ -n "$l" ] || continue
  case "$l" in
    *..*) echo "ERR path"; exit 15;;
    ACPI/?*|Kexts/?*|config.plist) ITEMS+=("$l");;
    *) echo "ERR path"; exit 15;;
  esac
done < "$LIST"
fin() {
  if [ "$STATE" = swap ]; then
    for r in ${DONE[@]+"${DONE[@]}"}; do
      zap "$r"
      if [ -e "$OC/$r.hfold" ]; then mv "$OC/$r.hfold" "$OC/$r"; fi
    done
    echo "ROLLED BACK"
  fi
  for r in ${ITEMS[@]+"${ITEMS[@]}"}; do zap "$r.hfnew"; done
  sync
  [ "$WE" = 1 ] && diskutil unmount "$DEV" >/dev/null 2>&1
  return 0
}
trap fin EXIT
trap 'exit 20' INT TERM HUP
[ -f "$OC/config.plist" ] || { echo "ERR no-opencore"; exit 11; }
[ ${#ITEMS[@]} -gt 0 ] || { echo "ERR empty"; exit 13; }
cmp -s "$OC/config.plist" "$EXPECT" || { echo "ERR changed-since-scan"; exit 14; }
NEED=0
for r in "${ITEMS[@]}"; do
  k=$(du -sk "$SRC/$r" | awk '{print $1}'); NEED=$((NEED + ${k:-0}))
done
FREE=$(df -Pk "$MP" | awk 'NR==2{print $4}')
[ "$FREE" -gt $((NEED + 1024)) ] || { echo "ERR space need=${NEED}K free=${FREE}K"; exit 16; }
export COPYFILE_DISABLE=1
for r in "${ITEMS[@]}"; do
  zap "$r.hfnew"; zap "$r.hfold"; mkdir -p "$(dirname "$OC/$r")"
  cp -R "$SRC/$r" "$OC/$r.hfnew" || { echo "ERR copy $r"; exit 12; }
  find "$OC/$r.hfnew" -name '._*' -delete
  diff -r "$SRC/$r" "$OC/$r.hfnew" >/dev/null || { echo "ERR verify $r"; exit 17; }
done
sync; STATE=swap
for r in "${ITEMS[@]}"; do
  if [ -e "$OC/$r" ]; then mv "$OC/$r" "$OC/$r.hfold" || { echo "ERR swap $r"; exit 18; }; fi
  DONE+=("$r")
  mv "$OC/$r.hfnew" "$OC/$r" || { echo "ERR swap $r"; exit 18; }
done
STATE=done
for r in "${ITEMS[@]}"; do zap "$r.hfold"; done
echo OK
