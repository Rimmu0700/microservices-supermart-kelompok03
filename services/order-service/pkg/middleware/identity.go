package middleware

import "github.com/gofiber/fiber/v3"

// Tugas 6 - propagasi identitas. API Gateway (KrakenD) memverifikasi JWT lalu menyuntikkan klaim `sub` dan `role`
// ke header internal berikut. Gateway SELALU menimpa nilai kiriman klien, dan rute publik tidak meneruskannya,
// sehingga service di jaringan privat cukup membaca header ini tanpa memanggil ulang auth-service.
const (
	HeaderUserID   = "X-User-ID"
	HeaderUserRole = "X-User-Role"
)

// GatewayIdentity mengembalikan identitas terverifikasi dari gateway; ok=false bila header tidak lengkap.
func GatewayIdentity(c fiber.Ctx) (userID, role string, ok bool) {
	userID = c.Get(HeaderUserID)
	role = c.Get(HeaderUserRole)
	return userID, role, userID != "" && role != ""
}
