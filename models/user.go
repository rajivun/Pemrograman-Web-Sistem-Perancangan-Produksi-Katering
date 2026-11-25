// Package models berisi struktur data dan akses data (query berparameter, aman dari SQL injection).
package models

import (
	"database/sql"
	"time"
)

// Querier dipenuhi oleh *sql.DB maupun *sql.Tx.
type Querier interface {
	QueryRow(query string, args ...any) *sql.Row
	Exec(query string, args ...any) (sql.Result, error)
}

type User struct {
	ID                          int64
	Username, Email, Nama, Role string
	PasswordHash                string
	CreatedAt, UpdatedAt        time.Time
}

const userCols = "id, username, email, password, nama, role, created_at, updated_at"

func scanUser(row *sql.Row) (*User, error) {
	u := &User{}
	err := row.Scan(&u.ID, &u.Username, &u.Email, &u.PasswordHash, &u.Nama, &u.Role, &u.CreatedAt, &u.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return u, err
}

// FindUserByEmail mengembalikan (nil, nil) bila tidak ada.
func FindUserByEmail(q Querier, email string) (*User, error) {
	return scanUser(q.QueryRow("SELECT "+userCols+" FROM users WHERE email = ?", email))
}

func CreateUser(q Querier, u *User) (int64, error) {
	r, err := q.Exec("INSERT INTO users (username, email, password, nama, role) VALUES (?,?,?,?,?)",
		u.Username, u.Email, u.PasswordHash, u.Nama, u.Role)
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

func UpdatePassword(q Querier, id int64, hash string) error {
	_, err := q.Exec("UPDATE users SET password = ? WHERE id = ?", hash, id)
	return err
}
