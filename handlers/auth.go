package handlers

import (
	"errors"
	"log"
	"net/http"

	"katering/services"
)

func (a *App) loggedIn(r *http.Request) bool {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}
	s, _ := a.Auth.Validate(c.Value)
	return s != nil
}

func (a *App) root(w http.ResponseWriter, r *http.Request) {
	if a.loggedIn(r) {
		http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// GET /login: tampilkan form; token CSRF (double-submit cookie) dibuat di sini.
func (a *App) loginPage(w http.ResponseWriter, r *http.Request) {
	if a.loggedIn(r) {
		http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
		return
	}
	tok := newCSRF()
	a.setCookie(w, r, csrfCookie, tok, "/login", 0)
	d := PageData{Title: "Masuk", CSRF: tok}
	if r.URL.Query().Get("info") == "logout" {
		d.Info = "Anda telah keluar dari sistem."
	}
	a.render(w, r, "login.html", http.StatusOK, d)
}

// POST /login: validasi CSRF -> autentikasi -> regenerasi session -> alihkan ke /dashboard.
func (a *App) loginSubmit(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Permintaan tidak valid.", http.StatusBadRequest)
		return
	}
	cc, err := r.Cookie(csrfCookie)
	if err != nil || !sameToken(cc.Value, r.PostFormValue("_csrf")) {
		tok := newCSRF()
		a.setCookie(w, r, csrfCookie, tok, "/login", 0)
		a.render(w, r, "login.html", http.StatusForbidden, PageData{Title: "Masuk", CSRF: tok,
			Error: "Sesi formulir tidak valid atau kedaluwarsa. Silakan coba lagi."})
		return
	}
	email, pw := r.PostFormValue("email"), r.PostFormValue("password")
	token, user, err := a.Auth.Login(email, pw, clientIP(r), r.UserAgent())
	if err != nil {
		d := PageData{Title: "Masuk", CSRF: cc.Value, Email: email} // email boleh diisi ulang; password tidak
		status := http.StatusUnauthorized
		var ie *services.InputError
		var te *services.TooManyError
		switch {
		case errors.As(err, &ie):
			d.Error, status = ie.Msg, http.StatusBadRequest
		case errors.As(err, &te):
			d.Error, status = te.Error(), http.StatusTooManyRequests
		case errors.Is(err, services.ErrCredentials):
			d.Error = services.ErrCredentials.Error()
		default:
			log.Printf("login error: %v", err) // detail hanya di log server
			d.Error, status = "Terjadi kesalahan pada server. Coba lagi nanti.", http.StatusInternalServerError
		}
		a.render(w, r, "login.html", status, d)
		return
	}
	// Regenerasi session: hancurkan session lama (jika ada) sebelum memberi yang baru.
	if old, err := r.Cookie(sessionCookie); err == nil {
		a.Auth.Destroy(old.Value)
	}
	a.setCookie(w, r, sessionCookie, token, "/", int(a.Auth.AbsTTL.Seconds()))
	a.clearCookie(w, r, csrfCookie, "/login")
	log.Printf("login berhasil: user_id=%d ip=%s", user.ID, clientIP(r))
	http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
}

// POST /logout: wajib token CSRF milik session; session dihancurkan di database + cookie dihapus.
func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	r.ParseForm()
	s := sessionFrom(r)
	if s == nil || !sameToken(s.CSRF, r.PostFormValue("_csrf")) {
		http.Error(w, "Permintaan logout tidak valid.", http.StatusForbidden)
		return
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		a.Auth.Destroy(c.Value)
	}
	a.clearCookie(w, r, sessionCookie, "/")
	http.Redirect(w, r, "/login?info=logout", http.StatusSeeOther)
}
