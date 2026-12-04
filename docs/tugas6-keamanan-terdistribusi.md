# Tugas 6 - Keamanan Terdistribusi (JWT, RBAC, Propagasi Identitas): Catatan Teknis

Cabang: `feat/distributed-security`. Dokumen kerja untuk laporan (Bagian I-IV).

## Ringkasan perubahan
| Area | Berkas | Isi |
|---|---|---|
| Klaim JWT | `services/auth-service/pkg/middleware/auth.go` | menambah klaim `sub` (= ID pengguna); `user_id`, `email`, `role`, `iss`, `iat`, `exp` tetap |
| Kebijakan tepi | `gateway/security/<domain>.json` | 106 rute diklasifikasikan: public 20, authenticated 37, customer 5, privileged 44 |
| Penyuntikan kebijakan | `gateway/build_krakend.py` | menambah `auth/validator` (HS256, `roles_key: role`, `propagate_claims` sub->X-User-ID, role->X-User-Role); membuang header identitas di rute publik; gagal bila ada rute tanpa kebijakan |
| Kunci | `gateway/gen_jwk.py`, `docker-compose.yml`, `.gitignore` | JWK simetris dibangkitkan dari `JWT_SECRET`, di-mount read-only, tidak di-commit |
| Layanan Go | `services/*/pkg/middleware/identity.go`, `auth.go` | `AuthRequired` memakai `X-User-ID`/`X-User-Role` dari gateway; cadangan validasi JWT bila tanpa gateway |
| Anti-BOLA | `services/order-service/internal/order/handler.go` | `ownsOrder` pada GetOrderByID, CancelOrder, AddOrderNote |
| Rate limit | `gateway/routes/order.json` | checkout dan order-summary memakai `strategy: header`, `key: X-User-ID` |
| Pengujian | `scripts/security/01..03` | skenario A-D, spoofing, isolasi kuota |

## Menjalankan
```bash
python3 gateway/gen_jwk.py                 # sekali; membuat gateway/symmetric-key.json dari JWT_SECRET (.env)
python3 gateway/build_krakend.py           # setelah mengubah routes/*.json atau security.json
docker compose -f docker-compose.yml up --build -d
bash scripts/security/01-uji-kontrol-akses-401-403.sh
bash scripts/security/02-uji-propagasi-identitas-dan-spoofing.sh
bash scripts/security/03-uji-rate-limit-per-identitas.sh     # tunggu >= 1 menit antar-jalankan
```
Akun uji (dari `seed.sql`, kata sandi `password123`): admin `admin@nusantara.co.id`, pelanggan A `wayan.putra@gmail.com`,
pelanggan B `dewi.lestari@yahoo.com`. (Tabel akun di README utama memakai email lain; skrip memakai email dari `seed.sql`
dan dapat diubah lewat variabel `USER_A_EMAIL`, `USER_B_EMAIL`, `ADMIN_EMAIL`.)

## Pemetaan peran panduan -> proyek
customer = `CUSTOMER`, admin = `SUPER_ADMIN`, staff = `WAREHOUSE_STAFF`; tambahan `COURIER`, `CS_AGENT`.
Aturan gateway menyalin aturan yang sudah ada di router tiap layanan (`RolesRequired` mengizinkan SUPER_ADMIN di semua rute
berperan; `StrictRolesRequired("CUSTOMER")` pada keranjang/checkout tidak mengizinkan admin).

## Catatan jujur
- Konfigurasi gateway diuji dengan KrakenD v2.6.3 asli dan backend pencatat header (401, 403, 200/201, spoofing ditimpa, 429 per pengguna).
  Kode Go hanya diperiksa sintaksnya (`gofmt -e`); build kontainer dan skrip `scripts/security/*` perlu dijalankan di mesin kelompok.
- Layanan mempercayai `X-User-ID`/`X-User-Role` karena hanya gateway yang terjangkau dari luar. Kontainer internal yang dikompromikan
  dapat memalsukan header; mitigasi lanjutan: mTLS/segmentasi jaringan dan RS256.
- Belum dicakup: pemeriksaan kepemilikan pada `payments/invoices/{id}` dan `invoices/order/{order_id}`.
- `.env` (berisi `JWT_SECRET`) belum ada di `.gitignore` pada repositori ini; pertimbangkan mengeluarkannya dari riwayat Git.
