// Package handlers berisi handler HTTP dan middleware.
package handlers

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"html/template"
	"io/fs"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"katering/config"
	"katering/models"
	"katering/services"
)

const (
	sessionCookie = "dapur_session"
	csrfCookie    = "dapur_login_csrf"
	flashCookie   = "dapur_flash"
)

type App struct {
	Auth *services.Auth
	Svc  *services.Service
	Cfg  config.Config
	Loc  *time.Location
	tpl  map[string]*template.Template
}

// PageData dikirim ke template. Password TIDAK PERNAH dimasukkan ke sini.
type PageData struct {
	Title, Active, Error, Info, Email, CSRF string
	FlashKind, FlashMsg                     string
	User                                    *models.User
	ExpiresAt                               string
	Form                                    url.Values // isian formulir (dipertahankan saat galat validasi)
	Data                                    any
}

type ctxKey int

const sessKey ctxKey = 1

func New(auth *services.Auth, svc *services.Service, cfg config.Config, loc *time.Location, tplFS fs.FS) (*App, error) {
	a := &App{Auth: auth, Svc: svc, Cfg: cfg, Loc: loc, tpl: map[string]*template.Template{}}
	names, err := fs.Glob(tplFS, "*.html")
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		if name == "layout.html" {
			continue
		}
		files := []string{name}
		if name != "login.html" {
			files = []string{"layout.html", name}
		}
		t, err := template.New(name).Funcs(funcMap()).ParseFS(tplFS, files...)
		if err != nil {
			return nil, err
		}
		a.tpl[name] = t
	}
	return a, nil
}

// Routes memasang semua rute. Aksi yang mengubah data hanya lewat POST dan wajib token CSRF.
func (a *App) Routes(static fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", noDir(http.FileServer(http.FS(static)))))
	mux.HandleFunc("GET /{$}", a.root)
	mux.HandleFunc("GET /login", a.loginPage)
	mux.HandleFunc("POST /login", a.loginSubmit)
	mux.Handle("POST /logout", a.requireAuth(http.HandlerFunc(a.logout)))

	p := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, a.protected(h)) }
	p("GET /dashboard", a.dashboard)
	// Bahan baku, satuan, harga
	p("GET /bahan", a.bahanList)
	p("GET /bahan/baru", a.bahanForm)
	p("POST /bahan/baru", a.bahanSimpan)
	p("GET /bahan/{id}", a.bahanDetail)
	p("GET /bahan/{id}/ubah", a.bahanForm)
	p("POST /bahan/{id}/ubah", a.bahanSimpan)
	p("POST /bahan/{id}/hapus", a.bahanHapus)
	p("POST /bahan/{id}/aktif", a.bahanAktif)
	p("POST /bahan/{id}/harga", a.bahanHarga)
	p("GET /satuan", a.satuanPage)
	p("POST /satuan", a.satuanTambah)
	p("POST /satuan/{kode}/hapus", a.satuanHapus)
	// Menu, komponen, resep
	p("GET /menu", a.menuList)
	p("GET /menu/baru", a.menuForm)
	p("POST /menu/baru", a.menuSimpan)
	p("GET /menu/{id}", a.menuDetail)
	p("POST /menu/{id}/ubah", a.menuSimpan)
	p("POST /menu/{id}/item", a.menuItemSimpan)
	p("POST /menu/{id}/item/{iid}/hapus", a.menuItemHapus)
	p("POST /menu/{id}/hapus", a.menuHapus)
	p("GET /komponen", a.komponenList)
	p("GET /komponen/baru", a.komponenForm)
	p("POST /komponen/baru", a.komponenSimpan)
	p("GET /komponen/{id}", a.komponenDetail)
	p("POST /komponen/{id}/ubah", a.komponenSimpan)
	p("POST /komponen/{id}/item", a.komponenItemSimpan)
	p("POST /komponen/{id}/item/{iid}/hapus", a.komponenItemHapus)
	p("POST /komponen/{id}/hapus", a.komponenHapus)
	// Pesanan & pelanggan
	p("GET /pesanan", a.pesananList)
	p("GET /pesanan/baru", a.pesananForm)
	p("POST /pesanan/baru", a.pesananSimpan)
	p("GET /pesanan/{id}", a.pesananDetail)
	p("GET /pesanan/{id}/ubah", a.pesananForm)
	p("POST /pesanan/{id}/ubah", a.pesananSimpan)
	p("POST /pesanan/{id}/batal", a.pesananBatal)
	p("GET /pelanggan", a.pelangganPage)
	p("POST /pelanggan", a.pelangganTambah)
	// Produksi, kebutuhan bahan, daftar belanja
	p("GET /produksi", a.produksiList)
	p("POST /produksi/hitung", a.produksiHitungForm)
	p("GET /produksi/{tanggal}", a.produksiDetail)
	p("POST /produksi/{tanggal}/hitung", a.produksiHitung)
	p("GET /produksi/{tanggal}/pemakaian", a.pemakaianForm)
	p("POST /produksi/{tanggal}/pemakaian", a.pemakaianSimpan)
	p("GET /kebutuhan", a.kebutuhanPage)
	// Pembelian & persediaan
	p("GET /pembelian", a.pembelianList)
	p("GET /pembelian/baru", a.pembelianForm)
	p("POST /pembelian/baru", a.pembelianSimpan)
	p("GET /pembelian/{id}", a.pembelianDetail)
	p("GET /stok", a.stokPage)
	p("GET /stok/riwayat", a.stokRiwayat)
	p("POST /stok/penyesuaian", a.stokPenyesuaian)
	// HPP & laporan
	p("GET /hpp", a.hppPage)
	p("POST /hpp/simpan", a.hppSimpan)
	p("GET /hpp/snapshot/{id}", a.hppSnapshot)
	p("GET /laporan", a.laporanIndex)
	p("GET /laporan/pemakaian", a.lapPemakaian)
	p("GET /laporan/pembelian", a.lapPembelian)
	p("GET /laporan/harga", a.lapHarga)
	p("GET /laporan/estimasi", a.lapEstimasi)
	return a.secureHeaders(mux)
}

// secureHeaders: header keamanan standar untuk semua respons.
func (a *App) secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; frame-ancestors 'none'; form-action 'self'; base-uri 'self'")
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			// Halaman dinamis tidak boleh disimpan cache/bfcache: tombol Back setelah logout
			// memaksa browser meminta ulang ke server, yang lalu mengalihkan ke /login.
			h.Set("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
			h.Set("Pragma", "no-cache")
			h.Set("Expires", "0")
		}
		next.ServeHTTP(w, r)
	})
}

// requireAuth: tanpa session sah -> hapus cookie, alihkan ke /login.
func (a *App) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err == nil {
			s, verr := a.Auth.Validate(c.Value)
			if verr != nil {
				log.Printf("validasi session gagal: %v", verr)
				http.Error(w, "Terjadi kesalahan pada server.", http.StatusInternalServerError)
				return
			}
			if s != nil {
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessKey, s)))
				return
			}
		}
		a.clearCookie(w, r, sessionCookie, "/")
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	})
}

// protected = requireAuth + verifikasi token CSRF pada setiap permintaan yang mengubah data (POST).
func (a *App) protected(h http.HandlerFunc) http.Handler {
	return a.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			if err := r.ParseForm(); err != nil {
				http.Error(w, "Permintaan tidak valid.", http.StatusBadRequest)
				return
			}
			if !sameToken(sessionFrom(r).CSRF, r.PostFormValue("_csrf")) {
				http.Error(w, "Token keamanan (CSRF) tidak valid. Muat ulang halaman lalu coba lagi.", http.StatusForbidden)
				return
			}
		}
		h(w, r)
	}))
}

func sessionFrom(r *http.Request) *services.Session {
	s, _ := r.Context().Value(sessKey).(*services.Session)
	return s
}

func (a *App) uid(r *http.Request) int64 { return sessionFrom(r).User.ID }

func (a *App) secure(r *http.Request) bool { return a.Cfg.CookieSecure || r.TLS != nil }

func (a *App) setCookie(w http.ResponseWriter, r *http.Request, name, val, path string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: val, Path: path, MaxAge: maxAge,
		HttpOnly: true, Secure: a.secure(r), SameSite: http.SameSiteLaxMode})
}

func (a *App) clearCookie(w http.ResponseWriter, r *http.Request, name, path string) {
	a.setCookie(w, r, name, "", path, -1)
}

// flash menyimpan pesan sekali-tampil (dibaca dan dihapus pada render berikutnya).
func (a *App) flash(w http.ResponseWriter, r *http.Request, kind, msg string) {
	v := base64.RawURLEncoding.EncodeToString([]byte(kind + "|" + msg))
	a.setCookie(w, r, flashCookie, v, "/", 60)
}

func (a *App) redirect(w http.ResponseWriter, r *http.Request, to, kind, msg string) {
	if msg != "" {
		a.flash(w, r, kind, msg)
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// fail menampilkan galat: pesan validasi apa adanya; galat sistem hanya dicatat di log.
func (a *App) errMsg(err error) string {
	if services.IsUserError(err) {
		return err.Error()
	}
	log.Printf("galat: %v", err)
	return "Terjadi kesalahan pada server. Coba lagi nanti."
}

func (a *App) render(w http.ResponseWriter, r *http.Request, name string, status int, d PageData) {
	if c, err := r.Cookie(flashCookie); err == nil {
		if b, err := base64.RawURLEncoding.DecodeString(c.Value); err == nil {
			if k, m, ok := strings.Cut(string(b), "|"); ok {
				d.FlashKind, d.FlashMsg = k, m
			}
		}
		a.clearCookie(w, r, flashCookie, "/")
	}
	if s := sessionFrom(r); s != nil {
		d.User, d.CSRF = s.User, s.CSRF
	}
	if d.Form == nil {
		d.Form = url.Values{}
	}
	t := a.tpl[name]
	if t == nil {
		log.Printf("template %s tidak ada", name)
		http.Error(w, "Halaman tidak tersedia.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	entry := name // halaman biasa dirender lewat layout.html; login.html berdiri sendiri
	if t.Lookup("layout.html") != nil {
		entry = "layout.html"
	}
	if err := t.ExecuteTemplate(w, entry, d); err != nil {
		log.Printf("render %s: %v", name, err)
	}
}

// page merender halaman layout dengan data (status 200).
func (a *App) page(w http.ResponseWriter, r *http.Request, name, active, title string, data any) {
	a.render(w, r, name, http.StatusOK, PageData{Title: title, Active: active, Data: data})
}

// pageErr merender ulang formulir dengan pesan galat dan isian pengguna.
func (a *App) pageErr(w http.ResponseWriter, r *http.Request, name, active, title string, data any, err error) {
	status := http.StatusUnprocessableEntity
	if !services.IsUserError(err) {
		status = http.StatusInternalServerError
	}
	a.render(w, r, name, status, PageData{Title: title, Active: active, Data: data, Form: r.PostForm, FlashKind: "danger", FlashMsg: a.errMsg(err)})
}

// ---------- pembantu parsing ----------

func pathID(r *http.Request, name string) int64 {
	n, _ := strconv.ParseInt(r.PathValue(name), 10, 64)
	return n
}

func formInt(r *http.Request, name string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue(name)), 10, 64)
	return n
}

// formDec membaca angka desimal; kosong -> nil tanpa galat.
func formDec(r *http.Request, name string) (*big.Rat, error) {
	s := strings.TrimSpace(r.FormValue(name))
	if s == "" {
		return nil, nil
	}
	v, err := services.ParseDec(s)
	if err != nil {
		return nil, services.UErr("Isian %q bukan angka yang valid", name)
	}
	return v, nil
}

func formDecReq(r *http.Request, name, label string) (*big.Rat, error) {
	v, err := formDec(r, name)
	if err != nil {
		return nil, services.UErr("%s harus berupa angka yang valid", label)
	}
	if v == nil {
		return nil, services.UErr("%s wajib diisi", label)
	}
	return v, nil
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func newCSRF() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func sameToken(a, b string) bool {
	return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// noDir mencegah daftar isi direktori pada /static/.
func noDir(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") || r.URL.Path == "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=3600")
		next.ServeHTTP(w, r)
	})
}
