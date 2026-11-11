#!/usr/bin/env bash
# End-to-end smoke test against a running instance.
# Usage: BASE=http://127.0.0.1:8080 USER=admin PASS=... scripts/smoke.sh
set -euo pipefail
BASE=${BASE:-http://127.0.0.1:8080}
USER=${USER_NAME:-admin}
PASS=${PASS:?set PASS}
JAR=$(mktemp)
H=(-H 'Content-Type: application/json' -H 'X-Requested-With: clash-sub')
ok() { printf '  \033[32m✔\033[0m %s\n' "$*"; }
fail() { printf '  \033[31m✘\033[0m %s\n' "$*"; exit 1; }
jqr() { python3 -c "import sys,json; d=json.load(sys.stdin); print(eval(sys.argv[1]))" "$1"; }

echo "== healthz"; [ "$(curl -s -o /dev/null -w '%{http_code}' $BASE/healthz)" = 200 ] && ok "healthz 200"
echo "== auth"
[ "$(curl -s -o /dev/null -w '%{http_code}' $BASE/api/nodes)" = 401 ] && ok "unauthenticated /api/nodes -> 401"
[ "$(curl -s -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/json' -d '{}' $BASE/api/auth/login)" = 403 ] && ok "login without CSRF header -> 403"
code=$(curl -s -c $JAR -o /dev/null -w '%{http_code}' "${H[@]}" -d "{\"username\":\"$USER\",\"password\":\"$PASS\"}" $BASE/api/auth/login)
[ "$code" = 200 ] || fail "login $code"; ok "login 200"
grep -q cs_session $JAR && ok "session cookie set (HttpOnly)"
C=(-b $JAR -c $JAR)

echo "== import"
LINKS=$(cat <<'L'
vmess://eyJ2IjoiMiIsInBzIjoi8J+HrfCfh7Ag6aaZ5rivIFZNZXNzIiwiYWRkIjoiaGsuZXhhbXBsZS5jb20iLCJwb3J0IjoiNDQzIiwiaWQiOiJiODMxMzgxZC02MzI0LTRkNTMtYWQ0Zi04Y2RhNDhiMzA4MTEiLCJhaWQiOiIwIiwic2N5IjoiYXV0byIsIm5ldCI6IndzIiwiaG9zdCI6ImhrLmV4YW1wbGUuY29tIiwicGF0aCI6Ii9yYXkiLCJ0bHMiOiJ0bHMifQ==
vless://b831381d-6324-4d53-ad4f-8cda48b30811@1.2.3.4:443?encryption=none&flow=xtls-rprx-vision&security=reality&sni=www.microsoft.com&fp=chrome&pbk=Z84J2IelR9ch3k8VtlVhhs5ycBUlXA7wHBWcBrjqnAw&sid=6ba85179e30d4fc2&type=tcp#🇯🇵 日本 Reality
trojan://password123@sg.example.com:443?sni=sg.example.com#🇸🇬 新加坡 Trojan
ss://YWVzLTI1Ni1nY206c3NwYXNzd29yZA@us.example.com:8388#🇺🇸 美国 SS
hysteria2://letmein@tw.example.com:443?sni=tw.example.com&obfs=salamander&obfs-password=gawrgura#🇹🇼 台湾 Hysteria2
tuic://b831381d-6324-4d53-ad4f-8cda48b30811:tuicpw@kr.example.com:443?congestion_control=bbr&alpn=h3&sni=kr.example.com#🇰🇷 韩国 TUIC
this is not a link
vless://id@host.example.com:443?security=reality#missing pbk
L
)
BODY=$(python3 -c 'import json,sys; print(json.dumps({"text": sys.stdin.read()}))' <<<"$LINKS")
R=$(curl -s "${C[@]}" "${H[@]}" -d "$BODY" $BASE/api/nodes/import)
[ "$(jqr 'len(d["ok"])' <<<"$R")" = 6 ] && ok "imported 6 nodes (vmess/vless-reality/trojan/ss/hy2/tuic)"
echo "$R" | jqr '"\n".join("     line %d: %s" % (f["line"], f["reason"]) for f in d["failed"])'
[ "$(jqr 'len(d["failed"])' <<<"$R")" = 2 ] && ok "2 failed lines reported with line numbers"
NODE_ID=$(jqr 'd["ok"][2]["id"]' <<<"$R")

echo "== subscription"
R=$(curl -s "${C[@]}" "${H[@]}" -d '{"name":"smoke 手机","traffic_total":107374182400,"traffic_used":5368709120,"expire_at":"2099-12-31T00:00:00Z"}' $BASE/api/subs)
SUB_ID=$(jqr 'd["id"]' <<<"$R"); TOKEN=$(jqr 'd["token"]' <<<"$R"); URL=$(jqr 'd["url"]' <<<"$R")
ok "created sub $SUB_ID, token ${TOKEN:0:6}… (${#TOKEN} chars), url ${URL%/*}/…"
HDR=$(mktemp); OUT1=$(curl -s -D $HDR -A 'clash-verge/v2.0' $BASE/s/$TOKEN)
grep -qi '^content-type: text/yaml; charset=utf-8' $HDR && ok "Content-Type text/yaml"
grep -qi "^content-disposition: attachment; filename\*=UTF-8''" $HDR && ok "Content-Disposition RFC5987"
grep -qi '^profile-update-interval: 24' $HDR && ok "Profile-Update-Interval: 24"
grep -qi '^subscription-userinfo: upload=0; download=5368709120; total=107374182400; expire=4102358400' $HDR && ok "Subscription-Userinfo"
grep -qi '^cache-control: no-store' $HDR && ok "Cache-Control: no-store"
grep -qi '^x-robots-tag: noindex' $HDR && ok "X-Robots-Tag noindex"
[ "$(grep -c '^  - name: ' <<<"$OUT1")" -ge 6 ] && ok "YAML contains proxies"
B64=$(curl -s -A 'Shadowrocket/2000' $BASE/s/$TOKEN | base64 -d | wc -l); [ "$B64" = 6 ] && ok "UA Shadowrocket -> base64 list (6 links)"
[ "$(curl -s -o /dev/null -w '%{http_code}' "$BASE/s/$TOKEN?target=singbox")" = 501 ] && ok "sing-box stub -> 501"

echo "== cache invalidation"
curl -s "${C[@]}" "${H[@]}" -X PATCH -d '{"name":"SG Renamed","port":8443}' $BASE/api/nodes/$NODE_ID >/dev/null
OUT2=$(curl -s -A clash $BASE/s/$TOKEN)
[ "$OUT1" != "$OUT2" ] && grep -q 'SG Renamed' <<<"$OUT2" && ok "node edit reflected immediately"

echo "== reset token"
NEW=$(curl -s "${C[@]}" "${H[@]}" -X POST $BASE/api/subs/$SUB_ID/reset-token | jqr 'd["token"]')
[ "$(curl -s -o /dev/null -w '%{http_code}' $BASE/s/$TOKEN)" = 404 ] && ok "old token -> 404"
[ "$(curl -s -o /dev/null -w '%{http_code}' $BASE/s/$NEW)" = 200 ] && ok "new token -> 200"
curl -s "${C[@]}" "${H[@]}" -X PATCH -d '{"enabled":false}' $BASE/api/subs/$SUB_ID >/dev/null
[ "$(curl -s -o /dev/null -w '%{http_code}' $BASE/s/$NEW)" = 404 ] && ok "disabled sub -> 404 (indistinguishable)"
curl -s "${C[@]}" "${H[@]}" -X PATCH -d '{"enabled":true}' $BASE/api/subs/$SUB_ID >/dev/null
echo "== security headers"
curl -s -D - -o /dev/null $BASE/ | grep -iE '^(content-security-policy|x-frame-options|x-content-type-options|referrer-policy|x-robots-tag):' | sed 's/^/     /'
echo "TOKEN=$NEW"
echo "ALL SMOKE CHECKS PASSED"
