// Package services berisi logika bisnis. File ini: autentikasi Admin (login, session, logout).
package services

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"katering/models"
)

// InputError = kesalahan validasi input yang aman ditampilkan apa adanya.
type InputError struct{ Msg string }

func (e *InputError) Error() string { return e.Msg }

// TooManyError = login diblokir sementara karena terlalu banyak percobaan gagal.
type TooManyError struct{ RetryAfter time.Duration }

func (e *TooManyError) Error() string {
	return fmt.Sprintf("Terlalu banyak percobaan login. Coba lagi dalam %d menit.", int(e.RetryAfter.Minutes())+1)
}

// ErrCredentials sengaja generik: tidak membedakan "email tidak ada" dan "password salah".
var ErrCredentials = errors.New("Email atau password salah.")

const RoleAdmin = "admin"

type Auth struct {
	db      *sql.DB
	AbsTTL  time.Duration // masa berlaku maksimum session
	IdleTTL time.Duration // batas tidak aktif
	perAcct *limiter
	perIP   *limiter
	dummy   string // hash palsu untuk menyamakan waktu respons saat email tidak ditemukan
}

func NewAuth(db *sql.DB, absTTL, idleTTL time.Duration) *Auth {
	d, _ := HashPassword("dummy-password-untuk-menyamakan-waktu")
	return &Auth{db: db, AbsTTL: absTTL, IdleTTL: idleTTL, dummy: d,
		perAcct: newLimiter(5, 15*time.Minute, 15*time.Minute),
		perIP:   newLimiter(20, 15*time.Minute, 15*time.Minute)}
}

func NormalizeEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func ValidateEmail(s string) error {
	if s == "" || len(s) > 191 {
		return &InputError{"Format email tidak valid."}
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || !strings.Contains(s[strings.Index(s, "@"):], ".") {
		return &InputError{"Format email tidak valid."}
	}
	return nil
}

func randToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // kegagalan CSPRNG tidak boleh diteruskan diam-diam
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(t string) string { h := sha256.Sum256([]byte(t)); return hex.EncodeToString(h[:]) }

// Login memverifikasi email+password. Sukses: membuat session BARU dan mengembalikan tokennya
// (token lama, bila ada, dihancurkan oleh pemanggil -> regenerasi session).
func (a *Auth) Login(email, password, ip, ua string) (token string, u *models.User, err error) {
	email = NormalizeEmail(email)
	if email == "" || password == "" {
		return "", nil, &InputError{"Email dan password wajib diisi."}
	}
	if err := ValidateEmail(email); err != nil {
		return "", nil, err
	}
	now := time.Now().UTC()
	acct, ipKey := "a|"+ip+"|"+email, "i|"+ip
	if b, wait := a.perAcct.check(acct, now); b {
		return "", nil, &TooManyError{wait}
	}
	if b, wait := a.perIP.check(ipKey, now); b {
		return "", nil, &TooManyError{wait}
	}
	user, err := models.FindUserByEmail(a.db, email)
	if err != nil {
		return "", nil, err
	}
	hash := a.dummy
	if user != nil {
		hash = user.PasswordHash
	}
	ok := CheckPassword(password, hash) // selalu dijalankan (waktu respons seragam)
	if user == nil || !ok || user.Role != RoleAdmin {
		a.perAcct.fail(acct, now)
		a.perIP.fail(ipKey, now)
		return "", nil, ErrCredentials
	}
	a.perAcct.reset(acct)
	token, _, _, err = a.createSession(user.ID, ip, ua)
	if err != nil {
		return "", nil, err
	}
	a.db.Exec("DELETE FROM sessions WHERE expires_at < ?", now) // bersih-bersih session kedaluwarsa
	return token, user, nil
}

func (a *Auth) createSession(userID int64, ip, ua string) (token, csrf string, exp time.Time, err error) {
	token, csrf = randToken(32), randToken(32)
	now := time.Now().UTC().Truncate(time.Second)
	exp = now.Add(a.AbsTTL)
	if len(ua) > 255 {
		ua = ua[:255]
	}
	_, err = a.db.Exec(`INSERT INTO sessions (id, user_id, csrf_token, ip, user_agent, created_at, last_seen_at, expires_at)
		VALUES (?,?,?,?,?,?,?,?)`, hashToken(token), userID, csrf, ip, ua, now, now, exp)
	return
}

type Session struct {
	User      *models.User
	CSRF      string
	ExpiresAt time.Time
}

var tokenRe = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// Validate mengembalikan session yang sah, atau (nil, nil) bila token tidak ada/kedaluwarsa/idle.
func (a *Auth) Validate(token string) (*Session, error) {
	if !tokenRe.MatchString(token) {
		return nil, nil
	}
	id := hashToken(token)
	s := &Session{User: &models.User{}}
	var last time.Time
	err := a.db.QueryRow(`SELECT s.csrf_token, s.expires_at, s.last_seen_at, u.id, u.username, u.email, u.nama, u.role
		FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.id = ?`, id).
		Scan(&s.CSRF, &s.ExpiresAt, &last, &s.User.ID, &s.User.Username, &s.User.Email, &s.User.Nama, &s.User.Role)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if now.After(s.ExpiresAt) || now.Sub(last) > a.IdleTTL || s.User.Role != RoleAdmin {
		a.db.Exec("DELETE FROM sessions WHERE id = ?", id)
		return nil, nil
	}
	if now.Sub(last) > time.Minute { // perpanjang masa idle, tanpa menulis di setiap request
		a.db.Exec("UPDATE sessions SET last_seen_at = ? WHERE id = ?", now.Truncate(time.Second), id)
	}
	return s, nil
}

// Destroy menghapus session di database (logout / regenerasi). Token tidak sah diabaikan.
func (a *Auth) Destroy(token string) error {
	if !tokenRe.MatchString(token) {
		return nil
	}
	_, err := a.db.Exec("DELETE FROM sessions WHERE id = ?", hashToken(token))
	return err
}

// ---------- Pembuatan / reset akun Admin (dipakai CLI, bukan halaman web) ----------

var usernameRe = regexp.MustCompile(`^[a-z0-9._-]{3,50}$`)

func (a *Auth) CreateAdmin(nama, username, email, password string) (int64, error) {
	nama, username, email = strings.TrimSpace(nama), strings.ToLower(strings.TrimSpace(username)), NormalizeEmail(email)
	if nama == "" || len(nama) > 100 {
		return 0, &InputError{"Nama wajib diisi (maksimal 100 karakter)."}
	}
	if !usernameRe.MatchString(username) {
		return 0, &InputError{"Username 3-50 karakter: huruf kecil, angka, titik, garis bawah, atau strip."}
	}
	if err := ValidateEmail(email); err != nil {
		return 0, err
	}
	if err := checkNewPassword(password); err != nil {
		return 0, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return 0, err
	}
	id, err := models.CreateUser(a.db, &models.User{Username: username, Email: email, PasswordHash: hash, Nama: nama, Role: RoleAdmin})
	var me *mysql.MySQLError
	if errors.As(err, &me) && me.Number == 1062 {
		return 0, &InputError{"Email atau username sudah terdaftar."}
	}
	return id, err
}

// ResetPassword mengganti password Admin dan menghancurkan semua session aktifnya.
func (a *Auth) ResetPassword(email, newPassword string) error {
	email = NormalizeEmail(email)
	if err := checkNewPassword(newPassword); err != nil {
		return err
	}
	u, err := models.FindUserByEmail(a.db, email)
	if err != nil {
		return err
	}
	if u == nil {
		return &InputError{"Akun dengan email tersebut tidak ditemukan."}
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	if err := models.UpdatePassword(a.db, u.ID, hash); err != nil {
		return err
	}
	_, err = a.db.Exec("DELETE FROM sessions WHERE user_id = ?", u.ID)
	return err
}

func checkNewPassword(p string) error {
	if len(p) < MinPassword || len(p) > MaxPassword {
		return &InputError{fmt.Sprintf("Password harus %d-%d karakter.", MinPassword, MaxPassword)}
	}
	return nil
}
