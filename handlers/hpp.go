package handlers

import (
	"net/http"

	"katering/services"
)

func (a *App) hppPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	menus, _ := a.Svc.ListMenu()
	mode := services.HargaRataRata
	if q.Get("dasar") == "terakhir" {
		mode = services.HargaTerakhir
	}
	d := map[string]any{"Menus": menus, "Mode": mode, "MenuID": formIntStr(q.Get("menu"))}
	if mid := formIntStr(q.Get("menu")); mid > 0 {
		h, err := a.Svc.HitungHPP(mid, mode)
		if err != nil {
			d["Err"] = a.errMsg(err)
		} else {
			d["H"] = h
		}
		d["Snap"], _ = a.Svc.ListSnapshotHPP(mid, 20)
	}
	d["Semua"], _ = a.Svc.ListSnapshotHPP(0, 10)
	a.page(w, r, "hpp.html", "hpp", "Perhitungan HPP", d)
}

func (a *App) hppSimpan(w http.ResponseWriter, r *http.Request) {
	mid := formInt(r, "menu_id")
	dasar := "rata"
	if r.FormValue("dasar") == services.HargaTerakhir {
		dasar = "terakhir"
	}
	id, err := a.Svc.SimpanHPP(mid, r.FormValue("dasar"), a.uid(r))
	if err != nil {
		a.redirect(w, r, "/hpp?menu="+itoa64(mid)+"&dasar="+dasar, "danger", a.errMsg(err))
		return
	}
	a.redirect(w, r, "/hpp/snapshot/"+itoa64(id), "success", "Snapshot HPP disimpan. Nilainya tidak akan berubah meskipun harga atau resep berubah.")
}

func (a *App) hppSnapshot(w http.ResponseWriter, r *http.Request) {
	s, err := a.Svc.GetSnapshotHPP(pathID(r, "id"))
	if err != nil || s == nil {
		a.redirect(w, r, "/hpp", "danger", "Snapshot tidak ditemukan.")
		return
	}
	a.page(w, r, "hpp_snapshot.html", "hpp", "Snapshot HPP "+s.MenuNama, s)
}
