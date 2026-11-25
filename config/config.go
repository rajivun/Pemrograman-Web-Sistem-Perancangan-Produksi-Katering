// Package config memuat konfigurasi aplikasi dari file .env dan variabel lingkungan.
package config

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	DBHost, DBPort, DBUser, DBPass, DBName string
	AppPort, Timezone                      string
	CookieSecure                           bool
	SessionTTLHours, SessionIdleMinutes    int
}

// Load membaca .env (jika ada) lalu variabel lingkungan. Variabel lingkungan menang.
func Load() Config {
	loadDotEnv(".env")
	return Config{
		DBHost:             get("DB_HOST", "127.0.0.1"),
		DBPort:             get("DB_PORT", "3306"),
		DBUser:             get("DB_USER", "root"),
		DBPass:             get("DB_PASS", ""),
		DBName:             get("DB_NAME", "katering_dapur_ibu"),
		AppPort:            get("APP_PORT", "8080"),
		Timezone:           get("APP_TIMEZONE", "Asia/Jakarta"),
		CookieSecure:       get("COOKIE_SECURE", "false") == "true",
		SessionTTLHours:    getInt("SESSION_TTL_HOURS", 8),
		SessionIdleMinutes: getInt("SESSION_IDLE_MINUTES", 120),
	}
}

func get(k, def string) string {
	if v, ok := os.LookupEnv(k); ok {
		return v
	}
	return def
}

func getInt(k string, def int) int {
	if n, err := strconv.Atoi(get(k, "")); err == nil && n > 0 {
		return n
	}
	return def
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		i := strings.Index(line, "=")
		if i < 0 {
			continue
		}
		k := strings.TrimSpace(line[:i])
		v := strings.Trim(strings.TrimSpace(line[i+1:]), `"'`)
		if _, exists := os.LookupEnv(k); !exists {
			os.Setenv(k, v)
		}
	}
}
