package main

import (
	"embed"
	"io/fs"
	"log"
	"net/http"
	"time"

	"katering/config"
	"katering/database"
	"katering/handlers"
	"katering/services"
)

//go:embed templates static
var assets embed.FS

func main() {
	cfg := config.Load()
	db, err := database.Connect(cfg)
	if err != nil {
		log.Fatalf("Tidak dapat terhubung ke database %q di %s:%s: %v\n"+
			"Periksa file .env dan pastikan sql/001_auth_admin.sql sudah diimpor.", cfg.DBName, cfg.DBHost, cfg.DBPort, err)
	}
	defer db.Close()

	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		loc = time.FixedZone("WIB", 7*3600)
	}
	auth := services.NewAuth(db, time.Duration(cfg.SessionTTLHours)*time.Hour, time.Duration(cfg.SessionIdleMinutes)*time.Minute)
	tplFS, _ := fs.Sub(assets, "templates")
	staticFS, _ := fs.Sub(assets, "static")
	app, err := handlers.New(auth, services.New(db, loc), cfg, loc, tplFS)
	if err != nil {
		log.Fatalf("template: %v", err)
	}
	srv := &http.Server{
		Addr: ":" + cfg.AppPort, Handler: app.Routes(staticFS),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
	}
	log.Printf("Dapur Ibu berjalan di http://localhost:%s (cookie Secure: %v)", cfg.AppPort, cfg.CookieSecure)
	log.Fatal(srv.ListenAndServe())
}
