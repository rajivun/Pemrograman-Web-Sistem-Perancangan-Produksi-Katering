package services

import (
	"strings"
	"testing"
	"time"
)

func TestHashPasswordBcrypt(t *testing.T) {
	h, err := HashPassword("Rahasia#2026")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$2a$12$") || strings.Contains(h, "Rahasia") {
		t.Fatalf("hash bukan bcrypt cost 12 / mengandung plaintext: %s", h)
	}
	if !CheckPassword("Rahasia#2026", h) || CheckPassword("rahasia#2026", h) || CheckPassword("", h) {
		t.Fatal("verifikasi password salah")
	}
	h2, _ := HashPassword("Rahasia#2026")
	if h == h2 {
		t.Fatal("salt harus acak: dua hash dari password sama tidak boleh identik")
	}
	if _, err := HashPassword(strings.Repeat("a", 73)); err == nil {
		t.Fatal("password > 72 byte harus ditolak")
	}
	if CheckPassword(strings.Repeat("a", 73), h) {
		t.Fatal("password > 72 byte tidak boleh lolos")
	}
}

func TestValidateEmail(t *testing.T) {
	for _, ok := range []string{"admin@dapuribu.id", "a.b+c@mail.co.id"} {
		if ValidateEmail(ok) != nil {
			t.Errorf("seharusnya valid: %s", ok)
		}
	}
	for _, bad := range []string{"", "bukan-email", "a@b", "Nama <a@b.com>", "a@b.com, c@d.com", "' OR 1=1 --", strings.Repeat("a", 200) + "@x.com"} {
		if ValidateEmail(bad) == nil {
			t.Errorf("seharusnya tidak valid: %q", bad)
		}
	}
	if NormalizeEmail("  Admin@DapurIbu.ID ") != "admin@dapuribu.id" {
		t.Error("normalisasi email salah")
	}
}

func TestLimiter(t *testing.T) {
	l := newLimiter(3, time.Minute, 10*time.Minute)
	now := time.Now()
	for i := 0; i < 2; i++ {
		l.fail("k", now)
		if b, _ := l.check("k", now); b {
			t.Fatal("belum boleh diblokir sebelum batas")
		}
	}
	l.fail("k", now)
	if b, wait := l.check("k", now); !b || wait <= 0 {
		t.Fatal("harus diblokir pada kegagalan ke-3")
	}
	if b, _ := l.check("lain", now); b {
		t.Fatal("key lain tidak boleh ikut diblokir")
	}
	if b, _ := l.check("k", now.Add(11*time.Minute)); b {
		t.Fatal("blokir harus berakhir")
	}
	l.fail("x", now)
	l.reset("x")
	l.fail("x", now)
	l.fail("x", now)
	if b, _ := l.check("x", now); b {
		t.Fatal("reset harus menghapus hitungan")
	}
}

func TestTokenHashing(t *testing.T) {
	a, b := randToken(32), randToken(32)
	if a == b || !tokenRe.MatchString(a) {
		t.Fatalf("token harus acak & berformat 43 karakter: %s", a)
	}
	if hashToken(a) == a || len(hashToken(a)) != 64 {
		t.Fatal("yang disimpan harus SHA-256 hex dari token")
	}
}

func TestCheckNewPassword(t *testing.T) {
	if checkNewPassword("abc") == nil || checkNewPassword(strings.Repeat("x", 73)) == nil || checkNewPassword("12345678") != nil {
		t.Fatal("aturan panjang password salah")
	}
}
