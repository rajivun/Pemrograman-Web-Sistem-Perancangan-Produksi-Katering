package services

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Querier dipenuhi oleh *sql.DB maupun *sql.Tx.
type Querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
}

// Service membungkus seluruh logika bisnis katering (bahan, resep, pesanan, produksi, stok, HPP).
type Service struct {
	DB        *sql.DB
	Loc       *time.Location
	FakeToday string // opsional (YYYY-MM-DD) untuk pengujian
}

func New(db *sql.DB, loc *time.Location) *Service { return &Service{DB: db, Loc: loc} }

// Today = tanggal hari ini (YYYY-MM-DD) pada zona waktu aplikasi.
func (s *Service) Today() string {
	if s.FakeToday != "" {
		return s.FakeToday
	}
	return time.Now().In(s.Loc).Format("2006-01-02")
}

func ParseDate(s string) (time.Time, error) { return time.Parse("2006-01-02", s) }

// UErr membuat kesalahan validasi/aturan bisnis yang aman ditampilkan ke pengguna.
func UErr(format string, a ...any) error { return &InputError{Msg: fmt.Sprintf(format, a...)} }

func IsUserError(err error) bool {
	var ie *InputError
	return errors.As(err, &ie)
}

var errSkip = errors.New("skip")

// tx menjalankan fn dalam satu transaksi database (commit bila sukses, rollback bila gagal).
func (s *Service) tx(fn func(tx *sql.Tx) error) error {
	t, err := s.DB.Begin()
	if err != nil {
		return err
	}
	if err := fn(t); err != nil {
		t.Rollback()
		return err
	}
	return t.Commit()
}
