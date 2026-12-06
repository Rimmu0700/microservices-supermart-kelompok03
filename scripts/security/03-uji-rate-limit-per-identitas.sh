#!/usr/bin/env bash
# =====================================================================================
# NAMA       : 03-uji-rate-limit-per-identitas.sh
# KATEGORI   : PEMBUKTIAN (Tugas 6 - Bagian IV)
# FUNGSI     : Pengguna A membanjiri GET /order-summary/{id} (batas 20/menit per X-User-ID) hingga 429, lalu
#              pengguna B (IP yang sama) tetap dilayani 200. Mencetak tabel verifikasi.
# DIJALANKAN : bash scripts/security/03-uji-rate-limit-per-identitas.sh   (tunggu >=1 menit bila sudah pernah dijalankan)
# =====================================================================================
source "$(dirname "${BASH_SOURCE[0]}")/_lib.sh"
TA="$(login "$USER_A_EMAIL")"; TB="$(login "$USER_B_EMAIL")"
[ -n "$TA" ] && [ -n "$TB" ] || { echo "[ERROR] login gagal"; exit 1; }
title "Pengguna A membanjiri (30 permintaan beruntun)"
CODES=""; for i in $(seq 1 30); do CODES="$CODES $(status "$BASE/order-summary/$ORDER_A" -H "Authorization: Bearer $TA")"; done; echo "  $CODES"
N200=$(echo "$CODES" | tr ' ' '\n' | grep -c '^200$'); N429=$(echo "$CODES" | tr ' ' '\n' | grep -c '^429$')
[ "$N429" -gt 0 ] && ok "A: ${N200}x HTTP 200 lalu ${N429}x HTTP 429" || bad "A tidak pernah terkena 429"
title "Pengguna B dari IP yang sama (segera setelah A ditolak)"
show "$BASE/order-summary/$ORDER_B" -H "Authorization: Bearer $TB"
SB="$(status "$BASE/order-summary/$ORDER_B" -H "Authorization: Bearer $TB")"; expect 200 "$SB" "B -> GET /order-summary/{id}"
SA="$(status "$BASE/order-summary/$ORDER_A" -H "Authorization: Bearer $TA")"; expect 429 "$SA" "A masih ditolak"
title "Tabel verifikasi"
printf '%-42s %-10s %s\n' "Skenario" "HTTP" "Keterangan"
printf '%-42s %-10s %s\n' "User A (burst)" "$SA" "kuota A habis"
printf '%-42s %-10s %s\n' "User B (normal, IP sama)" "$SB" "kuota B terpisah"
[ "$FAILED" = 0 ] && echo "${G}LULUS${NC}" || { echo "${R}GAGAL${NC}"; exit 1; }
