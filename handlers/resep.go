package handlers

import (
	"net/http"
	"net/url"

	"katering/services"
)

// ---------- Menu ----------

func (a *App) menuList(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Svc.ListMenu()
	if err != nil {
		a.redirect(w, r, "/dashboard", "danger", a.errMsg(err))
		return
	}
	a.page(w, r, "menu_list.html", "menu", "Data Menu dan Resep", rows)
}

func (a *App) menuForm(w http.ResponseWriter, r *http.Request) {
	a.render(w, r, "menu_form.html", http.StatusOK, PageData{Title: "Tambah Menu", Active: "menu", Form: url.Values{"jenis": {"NASI_KOTAK"}}})
}

func (a *App) menuSimpan(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	hj, err := formDec(r, "harga_jual")
	if err != nil {
		err = services.UErr("Harga jual harus berupa angka")
	}
	if err == nil {
		var nid int64
		nid, err = a.Svc.SaveMenu(id, services.MenuIn{Kode: r.FormValue("kode"), Nama: r.FormValue("nama"), Jenis: r.FormValue("jenis"),
			HargaJual: hj, Aktif: r.FormValue("aktif") == "1"}, a.uid(r))
		if err == nil {
			a.redirect(w, r, "/menu/"+itoa64(nid), "success", "Menu disimpan.")
			return
		}
	}
	if id > 0 {
		a.redirect(w, r, "/menu/"+itoa64(id), "danger", a.errMsg(err))
		return
	}
	a.pageErr(w, r, "menu_form.html", "menu", "Tambah Menu", nil, err)
}

func (a *App) menuDetail(w http.ResponseWriter, r *http.Request) {
	m, err := a.Svc.GetMenu(pathID(r, "id"))
	if err != nil || m == nil {
		a.redirect(w, r, "/menu", "danger", "Menu tidak ditemukan.")
		return
	}
	komp, _ := a.Svc.ListKomponen()
	units, _ := a.Svc.ListUnits()
	a.page(w, r, "menu_detail.html", "menu", "Menu: "+m.Nama, map[string]any{"M": m, "Komp": komp, "Units": units})
}

func (a *App) menuItemSimpan(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	q, err := formDecReq(r, "qty", "Jumlah")
	if err == nil {
		err = a.Svc.SaveMenuItem(id, formInt(r, "komponen_id"), q, r.FormValue("satuan"), a.uid(r))
	}
	if err != nil {
		a.redirect(w, r, "/menu/"+itoa64(id), "danger", a.errMsg(err))
		return
	}
	a.redirect(w, r, "/menu/"+itoa64(id), "success", "Komponen menu disimpan. Versi resep naik.")
}

func (a *App) menuItemHapus(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	if err := a.Svc.DeleteMenuItem(pathID(r, "iid"), a.uid(r)); err != nil {
		a.redirect(w, r, "/menu/"+itoa64(id), "danger", a.errMsg(err))
		return
	}
	a.redirect(w, r, "/menu/"+itoa64(id), "success", "Komponen dihapus dari menu.")
}

func (a *App) menuHapus(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	if err := a.Svc.DeleteMenu(id); err != nil {
		a.redirect(w, r, "/menu/"+itoa64(id), "danger", a.errMsg(err))
		return
	}
	a.redirect(w, r, "/menu", "success", "Menu dihapus.")
}

// ---------- Komponen ----------

func (a *App) komponenList(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Svc.ListKomponen()
	if err != nil {
		a.redirect(w, r, "/dashboard", "danger", a.errMsg(err))
		return
	}
	a.page(w, r, "komponen_list.html", "menu", "Komponen (Bahan Olahan)", rows)
}

func (a *App) komponenForm(w http.ResponseWriter, r *http.Request) {
	units, _ := a.Svc.ListUnits()
	a.render(w, r, "komponen_form.html", http.StatusOK, PageData{Title: "Tambah Komponen", Active: "menu", Data: units, Form: url.Values{"satuan_hasil": {"porsi"}}})
}

func (a *App) komponenSimpan(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	y, err := formDecReq(r, "yield", "Basis hasil resep")
	if err == nil {
		var nid int64
		nid, err = a.Svc.SaveKomponen(id, services.KomponenIn{Kode: r.FormValue("kode"), Nama: r.FormValue("nama"), SatuanHasil: r.FormValue("satuan_hasil"),
			Catatan: r.FormValue("catatan"), YieldQty: y, Aktif: r.FormValue("aktif") == "1"}, a.uid(r))
		if err == nil {
			a.redirect(w, r, "/komponen/"+itoa64(nid), "success", "Komponen disimpan.")
			return
		}
	}
	if id > 0 {
		a.redirect(w, r, "/komponen/"+itoa64(id), "danger", a.errMsg(err))
		return
	}
	units, _ := a.Svc.ListUnits()
	a.pageErr(w, r, "komponen_form.html", "menu", "Tambah Komponen", units, err)
}

func (a *App) komponenDetail(w http.ResponseWriter, r *http.Request) {
	k, err := a.Svc.GetKomponen(pathID(r, "id"))
	if err != nil || k == nil {
		a.redirect(w, r, "/komponen", "danger", "Komponen tidak ditemukan.")
		return
	}
	bahan, _ := a.Svc.ListBahan("", "", "aktif")
	all, _ := a.Svc.ListKomponen()
	var others []services.KomponenRow
	for _, x := range all {
		if x.ID != k.ID {
			others = append(others, x)
		}
	}
	units, _ := a.Svc.ListUnits()
	a.page(w, r, "komponen_detail.html", "menu", "Komponen: "+k.Nama, map[string]any{"K": k, "Bahan": bahan, "Komp": others, "Units": units})
}

func (a *App) komponenItemSimpan(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	q, err := formDecReq(r, "qty", "Jumlah")
	if err == nil {
		in := services.KompItemIn{KomponenID: id, Qty: q, Satuan: r.FormValue("satuan")}
		if r.FormValue("jenis") == "komponen" {
			in.SubID = formInt(r, "sub_id")
		} else {
			in.BahanID = formInt(r, "bahan_id")
		}
		err = a.Svc.SaveKomponenItem(in, a.uid(r))
	}
	if err != nil {
		a.redirect(w, r, "/komponen/"+itoa64(id), "danger", a.errMsg(err))
		return
	}
	a.redirect(w, r, "/komponen/"+itoa64(id), "success", "Baris resep disimpan. Versi resep naik.")
}

func (a *App) komponenItemHapus(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	if err := a.Svc.DeleteKomponenItem(pathID(r, "iid"), a.uid(r)); err != nil {
		a.redirect(w, r, "/komponen/"+itoa64(id), "danger", a.errMsg(err))
		return
	}
	a.redirect(w, r, "/komponen/"+itoa64(id), "success", "Baris resep dihapus.")
}

func (a *App) komponenHapus(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	if err := a.Svc.DeleteKomponen(id); err != nil {
		a.redirect(w, r, "/komponen/"+itoa64(id), "danger", a.errMsg(err))
		return
	}
	a.redirect(w, r, "/komponen", "success", "Komponen dihapus.")
}
