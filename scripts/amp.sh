#!/bin/sh
# Some HP laptops with the ALC285 audio chip switch their speaker amplifier on
# only after one of the chip's registers has been cleared. Linux does the same
# (ALC285_FIXUP_HP_GPIO_AMP_INIT). The amplifier forgets it while asleep, so
# this waits for the next wake: the clock then jumps further than the pause.
V="$(dirname "$0")/alc-verb"
amp() {
  o="$("$V" -q 0x20 0x500 0x65 2>&1; "$V" -q 0x20 0x400 0x0 2>&1)"
  case "$o" in *ailed*) return 1;; esac
}
try() { n=0; until amp; do n=$((n + 1)); [ $n -lt 12 ] || return; sleep 5; done; }
sleep 2; try; last="$(date +%s)"
while sleep 5; do
  now="$(date +%s)"
  if [ $((now - last)) -gt 15 ]; then sleep 2; try; now="$(date +%s)"; fi
  last="$now"
done
