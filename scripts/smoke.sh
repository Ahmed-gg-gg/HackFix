#!/bin/bash
# Starts a built HackFix the way a user would meet it and asks it about the
# computer it runs on. Changes nothing. For GitHub Actions, on real Windows and
# macOS machines.
# args: program [more arguments for it]
set -eu
APP="$1"; shift
D="$(mktemp -d)"; W="$D"
command -v cygpath >/dev/null && W="$(cygpath -w "$D")"
"$APP" -serve -data "$W" "$@" > "$D/said" 2>&1 & P=$!
trap 'kill $P 2>/dev/null || true' EXIT
for i in $(seq 60); do [ -s "$D/running" ] && break; sleep 0.5; done
U="$(cat "$D/running")"; T="${U#*#}"; B="${U%%#*}"
api() { # method path body, then how much of the answer to show
  curl -sS --noproxy '*' --max-time 180 -X "$1" -H "X-Token: $T" ${3:+-d "$3"} -w '\n%{http_code}' "${B}api/$2" > "$D/out"
  CODE="$(tail -1 "$D/out")"; sed '$d' "$D/out" > "$D/answer"; head -c "${4:-300}" "$D/answer"; echo
}
fine() { # a slow answer says 200 before it knows about an error
  [ "$CODE" = 200 ] && ! head -c 200 "$D/out" | grep -q '^ *{"error"' || { echo "FAIL: $CODE"; head -c 1000 "$D/out"; exit 1; }
}
echo "--- the page"; curl -sS --noproxy '*' "$B" | grep -c HackFix
echo "--- nothing works before the terms are accepted"
if [ "$(uname)" = Darwin ]; then SCAN=scan; else SCAN=pc/scan; fi
api POST "$SCAN" '{}' >/dev/null; [ "$CODE" != 200 ] || { echo "FAIL: no gate"; exit 1; }
api POST hello '{}' 300; fine
api POST agree "{\"id\":\"${TERMS:-2}\"}"; fine
if [ "$SCAN" = scan ]; then
  echo "--- which Mac"; api POST mac/who '{}' 1500; fine
  echo "--- its disks, systems and newest macOS"; api POST mac/scan '{}' 1500; fine
  api POST mac/latest '{}' 600; fine
  api POST mac/usb '{}' 600; fine
  echo "--- hackintosh scan"
fi
api POST "$SCAN" '{}' 1; fine
sed 's/{"id":[0-9]*,"name":"[^"]*","vendor":[^]]*\]},*//g' "$D/answer" | head -c 6000; echo
api POST quit '{}' || true
for i in $(seq 20); do kill -0 $P 2>/dev/null || break; sleep 0.5; done
kill -0 $P 2>/dev/null && { echo "FAIL: still running"; exit 1; }
echo "--- quit by itself"
