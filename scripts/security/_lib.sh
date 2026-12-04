#!/usr/bin/env bash
# Pustaka bersama skrip uji Tugas 6 (di-source oleh 01..03). Tidak dijalankan langsung.
set -uo pipefail
export MSYS_NO_PATHCONV=1
GW="${GW:-http://localhost:8000}"; BASE="$GW/api/v1"
ADMIN_EMAIL="${ADMIN_EMAIL:-admin@nusantara.co.id}"
USER_A_EMAIL="${USER_A_EMAIL:-wayan.putra@gmail.com}"     # pelanggan A (punya order ord00001-...-001 di seed.sql)
USER_B_EMAIL="${USER_B_EMAIL:-dewi.lestari@yahoo.com}"    # pelanggan B (punya order ord00001-...-002 di seed.sql)
PASSWORD="${PASSWORD:-password123}"
ORDER_A="${ORDER_A:-ord00001-0000-0000-0000-000000000001}"
ORDER_B="${ORDER_B:-ord00001-0000-0000-0000-000000000002}"
PY="$(command -v python3 || command -v python)"; [ -n "$PY" ] || { echo "[ERROR] python3 diperlukan"; exit 1; }
command -v curl >/dev/null || { echo "[ERROR] curl diperlukan"; exit 1; }
if [ -t 1 ]; then G=$'\033[32m'; R=$'\033[31m'; B=$'\033[36m'; BD=$'\033[1m'; NC=$'\033[0m'; else G=""; R=""; B=""; BD=""; NC=""; fi
FAILED=0
title(){ echo; echo "${BD}${B}== $* ==${NC}"; }
ok(){ echo "  ${G}[PASS]${NC} $*"; }
bad(){ echo "  ${R}[FAIL]${NC} $*"; FAILED=1; }
# login <email> -> mencetak token JWT
login(){ curl -s -X POST "$BASE/auth/login" -H 'Content-Type: application/json' -d "{\"email\":\"$1\",\"password\":\"$PASSWORD\"}" \
  | "$PY" -c 'import sys,json; d=json.load(sys.stdin); d=d.get("data",d); print(d.get("token") or d.get("access_token") or "")'; }
# jwt_payload <token> -> payload terdekode
jwt_payload(){ "$PY" -c 'import sys,base64,json; p=sys.argv[1].split(".")[1]; print(json.dumps(json.loads(base64.urlsafe_b64decode(p+"="*(-len(p)%4))),indent=2))' "$1"; }
# forge <token> <exp_offset|tamper> -> token kedaluwarsa (ditandatangani ulang dg kunci salah) atau payload dimodifikasi
forge(){ "$PY" - "$1" "$2" <<'PYEOF'
import sys,base64,json,hmac,hashlib
t,mode=sys.argv[1],sys.argv[2]; h,p,s=t.split(".")
b=lambda x: base64.urlsafe_b64encode(x).rstrip(b"=").decode()
d=json.loads(base64.urlsafe_b64decode(p+"="*(-len(p)%4)))
if mode=="tamper": d["role"]="SUPER_ADMIN"; print(f"{h}.{b(json.dumps(d,separators=(',',':')).encode())}.{s}")   # tanda tangan lama dipertahankan
else:
    d["exp"]=int(mode); np=b(json.dumps(d,separators=(',',':')).encode()); print(f"{h}.{np}.{b(hmac.new(b'kunci-salah',f'{h}.{np}'.encode(),hashlib.sha256).digest())}")
PYEOF
}
# status <curl args...> -> hanya kode HTTP
status(){ curl -s -o /dev/null -w '%{http_code}' "$@"; }
# show <curl args...> -> tampilkan perintah dan baris status + header penting (untuk tangkapan layar laporan)
show(){ echo; echo "\$ curl -i ${*//$'\n'/ }" | sed -E 's/(Bearer [A-Za-z0-9_-]{12})[A-Za-z0-9._-]*/\1.../g'; curl -s -i "$@" | head -n 12 | sed -E '/^(Vary|Date|Content-Length|Access-Control)/d'; echo; }
expect(){ local want="$1" got="$2" label="$3"; if [ "$got" = "$want" ]; then ok "$label -> HTTP $got"; else bad "$label -> diharapkan $want, didapat $got"; fi; }
