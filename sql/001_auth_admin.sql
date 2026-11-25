-- =====================================================================
-- Migration 001: autentikasi Admin (tabel users + sessions)
-- MySQL 8.x / MariaDB 10.5+. Impor:  mysql -u root -p < sql/001_auth_admin.sql
-- Aman dijalankan berulang kali (CREATE ... IF NOT EXISTS). Tidak ada akun bawaan:
-- akun Admin pertama dibuat dengan  go run ./cmd/createadmin  (lihat README.md).
-- =====================================================================
CREATE DATABASE IF NOT EXISTS katering_dapur_ibu
  CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
USE katering_dapur_ibu;

CREATE TABLE IF NOT EXISTS users (
  id          INT UNSIGNED NOT NULL AUTO_INCREMENT,
  username    VARCHAR(50)  NOT NULL,
  email       VARCHAR(191) NOT NULL,
  password    VARCHAR(255) NOT NULL COMMENT 'hash bcrypt, bukan plaintext',
  nama        VARCHAR(100) NOT NULL,
  role        ENUM('admin') NOT NULL DEFAULT 'admin',
  created_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uq_users_username (username),
  UNIQUE KEY uq_users_email (email)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Session sisi server. Yang disimpan hanya SHA-256 dari token (id), sehingga kebocoran
-- tabel ini tidak memungkinkan pembajakan session.
CREATE TABLE IF NOT EXISTS sessions (
  id            CHAR(64)     NOT NULL,
  user_id       INT UNSIGNED NOT NULL,
  csrf_token    CHAR(43)     NOT NULL,
  ip            VARCHAR(45)  NULL,
  user_agent    VARCHAR(255) NULL,
  created_at    DATETIME     NOT NULL,
  last_seen_at  DATETIME     NOT NULL,
  expires_at    DATETIME     NOT NULL,
  PRIMARY KEY (id),
  KEY ix_sessions_user (user_id),
  KEY ix_sessions_expires (expires_at),
  CONSTRAINT fk_sessions_user FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
