#!/usr/bin/env bash
# =====================================================================================
# NAMA       : 01-uji-kontrol-akses-401-403.sh
# KATEGORI   : PEMBUKTIAN (Tugas 6 - Bagian II, Skenario A-D)
# FUNGSI     : Membuktikan zona publik (200), tanpa/invalid token (401), pelanggaran RBAC (403), dan akses sah (200/201)
#              langsung di API Gateway. Menampilkan payload JWT hasil login.
# DIJALANKAN : python3 gateway/gen_jwk.py && docker compose up --build -d   (sekali)
#              bash scripts/security/01-uji-kontrol-akses-401-403.sh
# =====================================================================================
source "$(dirname "${BASH_SOURCE[0]}")/_lib.sh"
TA="$(login "$USER_A_EMAIL")"; TAD="$(login "$ADMIN_EMAIL")"
[ -n "$TA" ] && [ -n "$TAD" ] || { echo "[ERROR] login gagal (stack hidup? akun seed sesuai?)"; exit 1; }
title "Payload JWT hasil login ($USER_A_EMAIL)"; jwt_payload "$TA"
EXP="$(forge "$TA" 1000000000)"; TAM="$(forge "$TA" tamper)"

title "Skenario A - Akses publik tanpa token"
show "$BASE/catalog/products?limit=1"; expect 200 "$(status "$BASE/catalog/products")" "GET /catalog/products tanpa token"

title "Skenario B - Tanpa token / token kedaluwarsa / token dimodifikasi"
show "$BASE/orders/cart"
expect 401 "$(status "$BASE/orders/cart")" "tanpa header Authorization"
show "$BASE/orders/cart" -H "Authorization: Bearer $EXP"
expect 401 "$(status "$BASE/orders/cart" -H "Authorization: Bearer $EXP")" "token kedaluwarsa / tanda tangan salah"
show "$BASE/orders/cart" -H "Authorization: Bearer $TAM"
expect 401 "$(status "$BASE/orders/cart" -H "Authorization: Bearer $TAM")" "payload dimodifikasi (role=SUPER_ADMIN)"

title "Skenario C - Pelanggaran RBAC (customer memanggil rute admin)"
show -X POST "$BASE/catalog/products" -H "Authorization: Bearer $TA" -H 'Content-Type: application/json' -d '{}'
expect 403 "$(status -X POST "$BASE/catalog/products" -H "Authorization: Bearer $TA" -H 'Content-Type: application/json' -d '{}')" "customer -> POST /catalog/products"
expect 403 "$(status "$BASE/auth/users" -H "Authorization: Bearer $TA")" "customer -> GET /auth/users"

title "Skenario D - Akses sah sesuai peran"
show "$BASE/orders" -H "Authorization: Bearer $TA"
expect 200 "$(status "$BASE/orders" -H "Authorization: Bearer $TA")" "customer -> GET /orders"
expect 200 "$(status "$BASE/auth/users" -H "Authorization: Bearer $TAD")" "admin -> GET /auth/users"
expect 200 "$(status "$BASE/orders/cart" -H "Authorization: Bearer $TA")" "customer -> GET /orders/cart"
echo; [ "$FAILED" = 0 ] && echo "${G}SEMUA SKENARIO LULUS${NC}" || { echo "${R}ADA YANG GAGAL${NC}"; exit 1; }
