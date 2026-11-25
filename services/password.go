package services

import (
	"errors"

	"golang.org/x/crypto/bcrypt"
)

const (
	bcryptCost  = 12
	MinPassword = 8
	MaxPassword = 72 // batas bcrypt (byte)
)

// HashPassword menghasilkan hash bcrypt ($2a$12$...). Password asli tidak pernah disimpan.
func HashPassword(pw string) (string, error) {
	if len(pw) > MaxPassword {
		return "", errors.New("password terlalu panjang (maksimal 72 karakter)")
	}
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcryptCost)
	return string(b), err
}

// CheckPassword memeriksa password terhadap hash bcrypt (perbandingan waktu-konstan).
func CheckPassword(pw, hash string) bool {
	if len(pw) > MaxPassword {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}
