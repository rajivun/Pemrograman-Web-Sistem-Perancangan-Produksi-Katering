package handlers

import (
	"math/big"
	"net/http"
	"strings"

	"katering/services"
)

func (a *App) produksiList(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Svc.ListProduksi()
	if err != nil {
		a.redirect(w, r, "/dashboard", "danger", a.errMsg(err))
		return
	}
	a.page(w, r, "produksi_list.html", "produksi", "Perencanaan Produksi", map[string]any{"Rows": rows, "Hari": a.Svc.Today()})
}

func (a *App) produksiHitungForm(w http.ResponseWriter, r *http.Request) {
	tgl := strings.TrimSpace(r.FormValue("tanggal"))
	if _, err := a.Svc.HitungCascade(tgl, a.uid(r), true); err != nil {
		a.redirect(w, r, "/produksi", "danger", a.errMsg(err))
		return
	}
	a.redirect(w, r, "/produksi/"+tgl, "success", "Kebutuhan bahan tanggal "+tgl+" dihitung. Stok fisik tidak berubah.")
}

func (a *App) produksiDetail(w http.ResponseWriter, r *http.Request) {
	tgl := r.PathValue("tanggal")
	if _, err := services.ParseDate(tgl); err != nil {
		a.redirect(w, r, "/produksi", "danger", "Tanggal tidak valid.")
		return
	}
	p, _ := a.Svc.GetProduksi(tgl)
	menus, _ := a.Svc.MenuPorsiTanggal(tgl)
	orders, _ := a.Svc.PesananByProduksi(tgl)
	var total int64
	for _, m := range menus {
		total += m.Porsi
	}
	d := map[string]any{"Tgl": tgl, "P": p, "Menus": menus, "Orders": orders, "Total": total}
	if p != nil {
		rows, _ := a.Svc.KebutuhanRows(p.ID, true)
		d["Belanja"] = len(rows)
	}
	a.page(w, r, "produksi_detail.html", "produksi", "Rencana Produksi "+tgl, d)
}

func (a *App) produksiHitung(w http.ResponseWriter, r *http.Request) {
	tgl := r.PathValue("tanggal")
	back := "/produksi/" + tgl
	if r.FormValue("kembali") == "kebutuhan" {
		back = "/kebutuhan?tanggal=" + tgl
	}
	if _, err := a.Svc.HitungCascade(tgl, a.uid(r), true); err != nil {
		a.redirect(w, r, back, "danger", a.errMsg(err))
		return
	}
	a.redirect(w, r, back, "success", "Kebutuhan bahan dihitung ulang. Tidak ada transaksi stok yang dibuat.")
}

// GET /kebutuhan?tanggal= : kebutuhan bahan + daftar belanja satu tanggal produksi.
func (a *App) kebutuhanPage(w http.ResponseWriter, r *http.Request) {
	tgl := strings.TrimSpace(r.URL.Query().Get("tanggal"))
	list, _ := a.Svc.ListProduksi()
	if tgl == "" { // default: rencana terdekat yang sudah dihitung (>= hari ini), jika tidak ada yang terbaru
		hari := a.Svc.Today()
		for i := len(list) - 1; i >= 0; i-- {
			if list[i].ID > 0 && list[i].DihitungPada != "" && list[i].Tanggal >= hari {
				tgl = list[i].Tanggal
				break
			}
		}
		if tgl == "" {
			for _, x := range list {
				if x.ID > 0 && x.DihitungPada != "" {
					tgl = x.Tanggal
					break
				}
			}
		}
	}
	d := map[string]any{"Tgl": tgl, "List": list}
	if tgl != "" {
		if _, err := services.ParseDate(tgl); err != nil {
			a.redirect(w, r, "/kebutuhan", "danger", "Tanggal tidak valid.")
			return
		}
		p, _ := a.Svc.GetProduksi(tgl)
		d["P"] = p
		if p != nil && p.DihitungPada != "" {
			rows, _ := a.Svc.KebutuhanRows(p.ID, false)
			var belanja []services.KebutuhanRow
			for _, x := range rows {
				if x.JmlKemasan > 0 {
					belanja = append(belanja, x)
				}
			}
			menus, _ := a.Svc.MenuPorsiTanggal(tgl)
			var porsi int64
			for _, m := range menus {
				porsi += m.Porsi
			}
			d["Rows"], d["Belanja"], d["Total"], d["Porsi"] = rows, belanja, services.TotalBiayaEstimasi(belanja), porsi
		}
	}
	a.page(w, r, "kebutuhan.html", "kebutuhan", "Perencanaan Kebutuhan Bahan", d)
}

// ---------- Pemakaian aktual ----------

func (a *App) pemakaianForm(w http.ResponseWriter, r *http.Request) {
	tgl := r.PathValue("tanggal")
	p, _ := a.Svc.GetProduksi(tgl)
	if p == nil || p.DihitungPada == "" {
		a.redirect(w, r, "/produksi/"+tgl, "danger", "Hitung kebutuhan bahan tanggal ini terlebih dahulu.")
		return
	}
	if p.Status == "SELESAI" {
		a.redirect(w, r, "/laporan/pemakaian?tanggal="+tgl, "info", "Pemakaian tanggal ini sudah dicatat.")
		return
	}
	rows, _ := a.Svc.KebutuhanRows(p.ID, false)
	a.page(w, r, "pemakaian_form.html", "produksi", "Catat Pemakaian "+tgl, map[string]any{"Tgl": tgl, "Rows": rows})
}

func (a *App) pemakaianSimpan(w http.ResponseWriter, r *http.Request) {
	tgl := r.PathValue("tanggal")
	aktual := map[int64]*big.Rat{}
	for k, v := range r.PostForm {
		id, ok := strings.CutPrefix(k, "aktual_")
		if !ok || len(v) == 0 || strings.TrimSpace(v[0]) == "" {
			continue
		}
		bid := formIntStr(id)
		q, err := services.ParseDec(v[0])
		if err != nil || bid == 0 {
			a.redirect(w, r, "/produksi/"+tgl+"/pemakaian", "danger", "Pemakaian aktual harus berupa angka yang valid.")
			return
		}
		aktual[bid] = q
	}
	if err := a.Svc.CatatPemakaian(tgl, aktual, a.uid(r)); err != nil {
		a.redirect(w, r, "/produksi/"+tgl+"/pemakaian", "danger", a.errMsg(err))
		return
	}
	a.redirect(w, r, "/laporan/pemakaian?tanggal="+tgl, "success", "Pemakaian bahan dicatat, stok dikurangi, dan produksi ditandai selesai.")
}

func formIntStr(s string) int64 {
	var n int64
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int64(c-'0')
	}
	return n
}
