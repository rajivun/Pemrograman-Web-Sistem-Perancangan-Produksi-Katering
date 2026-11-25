package handlers

import (
	"net/http"
	"net/url"
	"strings"

	"katering/services"
)

type bahanFormData struct {
	Edit  bool
	Bahan *services.BahanRow
	Units []services.Unit
}

func (a *App) baseUnits() []services.Unit {
	all, _ := a.Svc.ListUnits()
	var out []services.Unit
	for _, u := range all {
		if u.Faktor.Cmp(services.R("1")) == 0 {
			out = append(out, u)
		}
	}
	return out
}

func (a *App) bahanList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rows, err := a.Svc.ListBahan(strings.TrimSpace(q.Get("q")), q.Get("kategori"), q.Get("status"))
	if err != nil {
		a.redirect(w, r, "/dashboard", "danger", a.errMsg(err))
		return
	}
	kat, _ := a.Svc.ListKategori()
	a.page(w, r, "bahan_list.html", "bahan", "Data Bahan Baku", map[string]any{"Rows": rows, "Kategori": kat, "Q": q.Get("q"), "Kat": q.Get("kategori"), "Status": q.Get("status")})
}

func (a *App) bahanForm(w http.ResponseWriter, r *http.Request) {
	d := bahanFormData{Units: a.baseUnits()}
	pd := PageData{Title: "Tambah Bahan Baku", Active: "bahan", Form: url.Values{"satuan_dasar": {"g"}}}
	if id := pathID(r, "id"); id > 0 {
		b, err := a.Svc.GetBahan(id)
		if err != nil || b == nil {
			a.redirect(w, r, "/bahan", "danger", "Bahan tidak ditemukan.")
			return
		}
		d.Edit, d.Bahan = true, b
		pd.Title = "Ubah Bahan Baku"
		aktif := ""
		if b.Aktif {
			aktif = "1"
		}
		pd.Form = url.Values{"kode": {b.Kode}, "nama": {b.Nama}, "kategori": {b.Kategori}, "satuan_dasar": {b.SatuanDasar},
			"satuan_beli": {b.SatuanBeli}, "isi_kemasan": {b.IsiKemasan}, "densitas": {b.Densitas}, "stok_min": {b.Minimum}, "aktif": {aktif}}
	}
	pd.Data = d
	a.render(w, r, "bahan_form.html", http.StatusOK, pd)
}

func (a *App) bahanSimpan(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	d := bahanFormData{Edit: id > 0, Units: a.baseUnits()}
	title := "Tambah Bahan Baku"
	if id > 0 {
		d.Bahan, _ = a.Svc.GetBahan(id)
		title = "Ubah Bahan Baku"
	}
	in := services.BahanIn{Kode: r.FormValue("kode"), Nama: r.FormValue("nama"), Kategori: r.FormValue("kategori"),
		SatuanDasar: r.FormValue("satuan_dasar"), SatuanBeli: r.FormValue("satuan_beli"), Aktif: r.FormValue("aktif") == "1"}
	var err error
	if in.IsiKemasan, err = formDecReq(r, "isi_kemasan", "Isi per kemasan"); err != nil {
		a.pageErr(w, r, "bahan_form.html", "bahan", title, d, err)
		return
	}
	if in.Densitas, err = formDec(r, "densitas"); err != nil {
		a.pageErr(w, r, "bahan_form.html", "bahan", title, d, services.UErr("Densitas harus berupa angka (g per mL) atau dikosongkan"))
		return
	}
	if in.StokMin, err = formDec(r, "stok_min"); err != nil {
		a.pageErr(w, r, "bahan_form.html", "bahan", title, d, services.UErr("Stok minimum harus berupa angka"))
		return
	}
	if id == 0 {
		if in.HargaKemasan, err = formDecReq(r, "harga", "Harga per kemasan"); err == nil {
			in.StokAwal, err = formDec(r, "stok_awal")
		}
		if err == nil {
			var nid int64
			if nid, err = a.Svc.CreateBahan(in, a.uid(r)); err == nil {
				a.redirect(w, r, "/bahan/"+itoa64(nid), "success", "Bahan baku berhasil ditambahkan.")
				return
			}
		}
	} else if err = a.Svc.UpdateBahan(id, in); err == nil {
		a.redirect(w, r, "/bahan/"+itoa64(id), "success", "Data bahan baku berhasil diperbarui.")
		return
	}
	a.pageErr(w, r, "bahan_form.html", "bahan", title, d, err)
}

func itoa64(n int64) string { return intStr(n) }

func (a *App) bahanDetail(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	b, err := a.Svc.GetBahan(id)
	if err != nil || b == nil {
		a.redirect(w, r, "/bahan", "danger", "Bahan tidak ditemukan.")
		return
	}
	harga, _ := a.Svc.RiwayatHarga(id, "", "")
	ledger, _ := a.Svc.RiwayatStok(id, "", "", 15)
	a.page(w, r, "bahan_detail.html", "bahan", "Bahan: "+b.Nama, map[string]any{"B": b, "Harga": harga, "Ledger": ledger, "Today": a.Svc.Today()})
}

func (a *App) bahanHapus(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	if err := a.Svc.DeleteBahan(id); err != nil {
		a.redirect(w, r, "/bahan/"+itoa64(id), "danger", a.errMsg(err))
		return
	}
	a.redirect(w, r, "/bahan", "success", "Bahan baku dihapus.")
}

func (a *App) bahanAktif(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	on := r.FormValue("aktif") == "1"
	if err := a.Svc.SetBahanAktif(id, on); err != nil {
		a.redirect(w, r, "/bahan/"+itoa64(id), "danger", a.errMsg(err))
		return
	}
	msg := "Bahan dinonaktifkan."
	if on {
		msg = "Bahan diaktifkan kembali."
	}
	a.redirect(w, r, "/bahan/"+itoa64(id), "success", msg)
}

func (a *App) bahanHarga(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	h, err := formDecReq(r, "harga", "Harga baru")
	if err == nil {
		err = a.Svc.UbahHarga(id, h, strings.TrimSpace(r.FormValue("tanggal")), a.uid(r))
	}
	if err != nil {
		a.redirect(w, r, "/bahan/"+itoa64(id), "danger", a.errMsg(err))
		return
	}
	a.redirect(w, r, "/bahan/"+itoa64(id), "success", "Harga baru dicatat. Riwayat harga lama tetap tersimpan.")
}

// ---------- Satuan & konversi ----------

func (a *App) satuanPage(w http.ResponseWriter, r *http.Request) {
	units, _ := a.Svc.ListUnits()
	bahan, _ := a.Svc.ListBahan("", "", "semua")
	q := r.URL.Query()
	d := map[string]any{"Units": units, "Bahan": bahan, "Q": q}
	if q.Get("qty") != "" {
		v, err := services.ParseDec(q.Get("qty"))
		if err != nil {
			d["Err"] = "Jumlah harus berupa angka"
		} else if res, err := a.Svc.KonversiSatuan(v, q.Get("dari"), q.Get("ke"), formInt(r, "bahan")); err != nil {
			d["Err"] = err.Error()
		} else {
			d["Hasil"] = res
		}
	}
	a.page(w, r, "satuan.html", "bahan", "Satuan & Konversi", d)
}

func (a *App) satuanTambah(w http.ResponseWriter, r *http.Request) {
	f, err := formDecReq(r, "faktor", "Faktor konversi")
	if err == nil {
		err = a.Svc.AddUnit(r.FormValue("kode"), r.FormValue("nama"), r.FormValue("dimensi"), f)
	}
	if err != nil {
		a.redirect(w, r, "/satuan", "danger", a.errMsg(err))
		return
	}
	a.redirect(w, r, "/satuan", "success", "Satuan ditambahkan.")
}

func (a *App) satuanHapus(w http.ResponseWriter, r *http.Request) {
	if err := a.Svc.DeleteUnit(r.PathValue("kode")); err != nil {
		a.redirect(w, r, "/satuan", "danger", a.errMsg(err))
		return
	}
	a.redirect(w, r, "/satuan", "success", "Satuan dihapus.")
}
