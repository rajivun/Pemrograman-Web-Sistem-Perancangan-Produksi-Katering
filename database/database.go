// Package database membuka koneksi ke MySQL/MariaDB.
package database

import (
	"database/sql"
	"net"
	"time"

	"github.com/go-sql-driver/mysql"

	"katering/config"
)

func Connect(c config.Config) (*sql.DB, error) {
	cfg := mysql.NewConfig()
	cfg.User = c.DBUser
	cfg.Passwd = c.DBPass
	cfg.Net = "tcp"
	cfg.Addr = net.JoinHostPort(c.DBHost, c.DBPort)
	cfg.DBName = c.DBName
	cfg.ParseTime = true // DATETIME -> time.Time (UTC)
	cfg.Loc = time.UTC
	cfg.Params = map[string]string{"charset": "utf8mb4", "sql_mode": "'STRICT_ALL_TABLES,NO_ENGINE_SUBSTITUTION'"}
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(20)
	db.SetConnMaxLifetime(5 * time.Minute)
	if err := db.Ping(); err != nil {
		return nil, err
	}
	return db, nil
}
