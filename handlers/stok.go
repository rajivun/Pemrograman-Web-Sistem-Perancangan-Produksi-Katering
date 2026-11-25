package handlers

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"katering/services"
)

const barisPembelian = 10

type pembelianFormData struct {
	Bahan []services.BahanRow
	Rows  int
	Ref   string
}

func (a *App) pembelianList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rows, err := a.Svc.ListPembelian(q.Get("dari"), q.Get("sampai"))
	if err != nil {
		a.redirect(w, r, "/dashboard", "danger", a.errMsg(err))
		return
	}
	a.page(w, r, "pembelian_list.html", "pembelian", "Pembelian Bahan", map[string]any{"Rows": rows, "Q": q})
}

func (a *App) pembelianFormData() pembelianFormData {
	b, _ := a.Svc.ListBahan("", "", "aktif")
	return pembelianFormData{Bahan: b, Rows: barisPembelian}
}

// GET /pembelian/baru?tanggal=YYYY-MM-DD memberi isian awal dari daftar belanja tanggal produksi tersebut.
func (a *App) pembelianForm(w http.ResponseWriter, r *http.Request) {
	d := a.pembelianFormData()
	f := url.Values{"tanggal": {a.Svc.Today()}}
	if ref := r.URL.Query().Get("tanggal"); ref != "" {
		if p, _ := a.Svc.GetProduksi(ref); p != nil {
			rows, _ := a.Svc.KebutuhanRows(p.ID, true)
			for i, x := range rows {
				if i >= d.Rows {
					break
				}
				f.Add("bahan_id", itoa64(x.BahanID))
				f.Add("jml", strconv.FormatInt(x.JmlKemasan, 10))
				f.Add("harga", x.HargaKemasan)
			}
			f.Set("ref", ref)
			d.Ref = ref
		}
	}
	a.render(w, r, "pembelian_form.html", http.StatusOK, PageData{Title: "Catat Pembelian Bahan", Active: "pembelian", Data: d, Form: f})
}

func (a *App) pembelianSimpan(w http.ResponseWriter, r *http.Request) {
	d := a.pembelianFormData()
	in := services.PembelianIn{Tanggal: strings.TrimSpace(r.FormValue("tanggal")), Pemasok: strings.TrimSpace(r.FormValue("pemasok")), Catatan: strings.TrimSpace(r.FormValue("catatan"))}
	if ref := r.FormValue("ref"); ref != "" {
		if p, _ := a.Svc.GetProduksi(ref); p != nil {
			in.ProduksiID = p.ID
		}
	}
	ids, jml, harga := r.PostForm["bahan_id"], r.PostForm["jml"], r.PostForm["harga"]
	var err error
	for i, s := range ids {
		bid, _ := strconv.ParseInt(s, 10, 64)
		if bid == 0 {
			continue
		}
		it := services.PembelianItemIn{BahanID: bid}
		if i < len(jml) {
			if it.Jml, err = services.ParseDec(jml[i]); err != nil {
				err = services.UErr("Jumlah kemasan baris %d harus berupa angka", i+1)
				break
			}
		}
		if i < len(harga) {
			if it.Harga, err = services.ParseDec(harga[i]); err != nil {
				err = services.UErr("Harga baris %d harus berupa angka", i+1)
				break
			}
		}
		in.Items = append(in.Items, it)
	}
	if err == nil {
		var id int64
		var no string
		if id, no, err = a.Svc.CatatPembelian(in, a.uid(r)); err == nil {
			a.redirect(w, r, "/pembelian/"+itoa64(id), "success", "Pembelian "+no+" dicatat. Stok bertambah dan daftar belanja diperbarui.")
			return
		}
	}
	a.pageErr(w, r, "pembelian_form.html", "pembelian", "Catat Pembelian Bahan", d, err)
}

func (a *App) pembelianDetail(w http.ResponseWriter, r *http.Request) {
	p, items, err := a.Svc.GetPembelian(pathID(r, "id"))
	if err != nil || p == nil {
		a.redirect(w, r, "/pembelian", "danger", "Pembelian tidak ditemukan.")
		return
	}
	a.page(w, r, "pembelian_detail.html", "pembelian", "Pembelian "+p.No, map[string]any{"P": p, "Items": items})
}

func (a *App) stokPage(w http.ResponseWriter, r *http.Request) {
	rows, total, err := a.Svc.ListStok()
	if err != nil {
		a.redirect(w, r, "/dashboard", "danger", a.errMsg(err))
		return
	}
	diff, _ := a.Svc.CekKonsistensiStok()
	a.page(w, r, "stok_saldo.html", "pembelian", "Saldo Stok", map[string]any{"Rows": rows, "Total": total, "Hari": a.Svc.Today(), "Diff": diff})
}

func (a *App) stokRiwayat(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rows, err := a.Svc.RiwayatStok(formIntStr(q.Get("bahan")), q.Get("dari"), q.Get("sampai"), 300)
	if err != nil {
		a.redirect(w, r, "/stok", "danger", a.errMsg(err))
		return
	}
	bahan, _ := a.Svc.ListBahan("", "", "semua")
	a.page(w, r, "stok_riwayat.html", "pembelian", "Riwayat Transaksi Stok", map[string]any{"Rows": rows, "Bahan": bahan, "Q": q})
}

func (a *App) stokPenyesuaian(w http.ResponseWriter, r *http.Request) {
	v, err := formDecReq(r, "saldo", "Saldo baru")
	if err == nil {
		err = a.Svc.PenyesuaianStok(formInt(r, "bahan_id"), v, strings.TrimSpace(r.FormValue("tanggal")), r.FormValue("alasan"), a.uid(r))
	}
	if err != nil {
		a.redirect(w, r, "/stok", "danger", a.errMsg(err))
		return
	}
	a.redirect(w, r, "/stok", "success", "Penyesuaian stok dicatat di riwayat transaksi.")
}
