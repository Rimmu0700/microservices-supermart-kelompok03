#!/usr/bin/env bash
# =====================================================================================
# NAMA       : 02-uji-propagasi-identitas-dan-spoofing.sh
# KATEGORI   : PEMBUKTIAN (Tugas 6 - Bagian III)
# FUNGSI     : Membuktikan gateway menimpa header identitas palsu (X-User-ID / X-User-Role) dengan klaim JWT asli,
#              dan layanan Go memakai identitas itu untuk memfilter kepemilikan data (anti-BOLA).
# DIJALANKAN : bash scripts/security/02-uji-propagasi-identitas-dan-spoofing.sh
# =====================================================================================
source "$(dirname "${BASH_SOURCE[0]}")/_lib.sh"
TA="$(login "$USER_A_EMAIL")"; TB="$(login "$USER_B_EMAIL")"
[ -n "$TA" ] && [ -n "$TB" ] || { echo "[ERROR] login gagal"; exit 1; }

title "Spoofing 1 - JWT valid milik A + X-User-ID: palsu-999 (GET /auth/me)"
show "$BASE/auth/me" -H "Authorization: Bearer $TA" -H "X-User-ID: palsu-999" -H "X-User-Role: SUPER_ADMIN"
BODY="$(curl -s "$BASE/auth/me" -H "Authorization: Bearer $TA" -H "X-User-ID: palsu-999" -H "X-User-Role: SUPER_ADMIN")"
echo "$BODY" | grep -q "$USER_A_EMAIL" && ok "profil yang kembali tetap milik $USER_A_EMAIL (header palsu ditimpa klaim sub)" || bad "profil bukan milik A: $BODY"

title "Spoofing 2 - eskalasi peran: customer + X-User-Role: SUPER_ADMIN ke rute admin"
expect 403 "$(status -X POST "$BASE/catalog/products" -H "Authorization: Bearer $TA" -H "X-User-Role: SUPER_ADMIN" -H 'Content-Type: application/json' -d '{}')" "RBAC diputuskan dari klaim JWT, bukan header klien"

title "Spoofing 3 - tanpa token, hanya header identitas"
show "$BASE/orders" -H "X-User-ID: admin-001" -H "X-User-Role: SUPER_ADMIN"
expect 401 "$(status "$BASE/orders" -H "X-User-ID: admin-001" -H "X-User-Role: SUPER_ADMIN")" "header identitas tanpa token tidak dipercaya"

title "Anti-BOLA di layanan Go (order-service membaca X-User-ID)"
expect 200 "$(status "$BASE/orders/$ORDER_A" -H "Authorization: Bearer $TA")" "A membaca pesanan miliknya"
show "$BASE/orders/$ORDER_A" -H "Authorization: Bearer $TB"
expect 403 "$(status "$BASE/orders/$ORDER_A" -H "Authorization: Bearer $TB")" "B membaca pesanan milik A"
expect 403 "$(status "$BASE/orders/$ORDER_A" -H "Authorization: Bearer $TB" -H "X-User-ID: u0000001-0000-0000-0000-000000000003")" "B memalsukan X-User-ID milik A"
echo; [ "$FAILED" = 0 ] && echo "${G}SEMUA SKENARIO LULUS${NC}" || { echo "${R}ADA YANG GAGAL${NC}"; exit 1; }
