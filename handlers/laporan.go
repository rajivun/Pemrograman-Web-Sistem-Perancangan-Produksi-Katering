package handlers

import (
	"net/http"
	"strings"

	"katering/services"
)

func (a *App) laporanIndex(w http.ResponseWriter, r *http.Request) {
	a.page(w, r, "laporan.html", "laporan", "Laporan", nil)
}

func (a *App) lapPemakaian(w http.ResponseWriter, r *http.Request) {
	tgl := strings.TrimSpace(r.URL.Query().Get("tanggal"))
	selesai, _ := a.Svc.TanggalProduksiSelesai()
	if tgl == "" && len(selesai) > 0 {
		tgl = selesai[0]
	}
	d := map[string]any{"Tgl": tgl, "Selesai": selesai}
	if tgl != "" {
		lap, err := a.Svc.LaporanPemakaian(tgl)
		if err != nil {
			a.redirect(w, r, "/laporan", "danger", a.errMsg(err))
			return
		}
		d["L"] = lap
	}
	a.page(w, r, "lap_pemakaian.html", "laporan", "Laporan Pemakaian Aktual vs Rencana", d)
}

func (a *App) lapPembelian(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rows, err := a.Svc.ListPembelian(q.Get("dari"), q.Get("sampai"))
	if err != nil {
		a.redirect(w, r, "/laporan", "danger", a.errMsg(err))
		return
	}
	var tot []string
	for _, x := range rows {
		tot = append(tot, x.Total)
	}
	a.page(w, r, "lap_pembelian.html", "laporan", "Laporan Riwayat Pembelian", map[string]any{"Rows": rows, "Q": q, "Total": services.SumStr(tot, 2)})
}

func (a *App) lapHarga(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rows, err := a.Svc.RiwayatHarga(formIntStr(q.Get("bahan")), q.Get("dari"), q.Get("sampai"))
	if err != nil {
		a.redirect(w, r, "/laporan", "danger", a.errMsg(err))
		return
	}
	bahan, _ := a.Svc.ListBahan("", "", "semua")
	a.page(w, r, "lap_harga.html", "laporan", "Laporan Riwayat Perubahan Harga", map[string]any{"Rows": rows, "Bahan": bahan, "Q": q})
}

func (a *App) lapEstimasi(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	orders, _ := a.Svc.ListPesanan("", "", "", "")
	d := map[string]any{"Orders": orders, "Sel": formIntStr(q.Get("pesanan"))}
	mode := services.HargaRataRata
	if q.Get("dasar") == "terakhir" {
		mode = services.HargaTerakhir
	}
	d["Mode"] = mode
	if id := formIntStr(q.Get("pesanan")); id > 0 {
		p, _ := a.Svc.GetPesanan(id)
		total, rincian, err := a.Svc.EstimasiBiayaPesanan(id, mode)
		if err != nil {
			d["Err"] = a.errMsg(err)
		}
		d["P"], d["Total"], d["Rincian"] = p, total, rincian
	}
	a.page(w, r, "lap_estimasi.html", "laporan", "Estimasi Biaya Bahan per Pesanan", d)
}
