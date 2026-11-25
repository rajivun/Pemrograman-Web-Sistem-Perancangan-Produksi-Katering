package handlers

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"katering/services"
)

const barisPesanan = 6

type pesananFormData struct {
	Edit        bool
	P           *services.PesananDetail
	Pelanggan   []services.Pelanggan
	Menu        []services.MenuRow
	Rows        int
	Locked      bool
	Batas, Hari string
}

func (a *App) pesananFormData(id int64) (pesananFormData, error) {
	d := pesananFormData{Rows: barisPesanan, Hari: a.Svc.Today()}
	d.Pelanggan, _ = a.Svc.ListPelanggan()
	all, _ := a.Svc.ListMenu()
	for _, m := range all {
		if m.Aktif {
			d.Menu = append(d.Menu, m)
		}
	}
	if id > 0 {
		p, err := a.Svc.GetPesanan(id)
		if err != nil || p == nil {
			return d, services.UErr("Pesanan tidak ditemukan")
		}
		d.Edit, d.P, d.Locked, d.Batas = true, p, p.Terkunci, p.BatasUbah
	}
	return d, nil
}

func (a *App) pesananList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rows, err := a.Svc.ListPesanan(q.Get("status"), q.Get("dari"), q.Get("sampai"), strings.TrimSpace(q.Get("q")))
	if err != nil {
		a.redirect(w, r, "/dashboard", "danger", a.errMsg(err))
		return
	}
	a.page(w, r, "pesanan_list.html", "pesanan", "Data Pesanan", map[string]any{"Rows": rows, "Q": q, "Hari": a.Svc.Today()})
}

func (a *App) pesananForm(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	d, err := a.pesananFormData(id)
	if err != nil {
		a.redirect(w, r, "/pesanan", "danger", err.Error())
		return
	}
	title := "Pesanan Baru"
	f := url.Values{"tgl_pesan": {d.Hari}, "jenis": {"NASI_KOTAK"}}
	if d.Edit {
		title = "Ubah Pesanan " + d.P.No
		p := d.P
		f = url.Values{"pelanggan_id": {itoa64(p.PelangganID)}, "jenis": {p.Jenis}, "tgl_pesan": {p.TglPesan}, "tgl_acara": {p.TglAcara},
			"tgl_produksi": {p.TglProduksi}, "catatan": {p.Catatan}}
		for _, it := range p.Items {
			f.Add("menu_id", itoa64(it.MenuID))
			f.Add("porsi", itoa64(it.Porsi))
		}
	}
	a.render(w, r, "pesanan_form.html", http.StatusOK, PageData{Title: title, Active: "pesanan", Data: d, Form: f})
}

func (a *App) pesananSimpan(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	d, derr := a.pesananFormData(id)
	title := "Pesanan Baru"
	if d.Edit {
		title = "Ubah Pesanan " + d.P.No
	}
	if derr != nil {
		a.redirect(w, r, "/pesanan", "danger", derr.Error())
		return
	}
	in := services.OrderIn{TglPesan: strings.TrimSpace(r.FormValue("tgl_pesan")), TglAcara: strings.TrimSpace(r.FormValue("tgl_acara")),
		TglProduksi: strings.TrimSpace(r.FormValue("tgl_produksi")), Jenis: r.FormValue("jenis"), Catatan: strings.TrimSpace(r.FormValue("catatan"))}
	if in.TglProduksi == "" {
		in.TglProduksi = in.TglAcara // default: produksi pada hari acara
	}
	in.PelangganID = formInt(r, "pelanggan_id")
	var err error
	if in.PelangganID == 0 && strings.TrimSpace(r.FormValue("pelanggan_baru")) != "" {
		in.PelangganID, err = a.Svc.AddPelanggan(r.FormValue("pelanggan_baru"), r.FormValue("pelanggan_telp"), "", r.FormValue("pelanggan_tipe"))
	}
	menus, porsi := r.PostForm["menu_id"], r.PostForm["porsi"]
	for i, m := range menus {
		mid, _ := strconv.ParseInt(m, 10, 64)
		if mid == 0 {
			continue
		}
		p := int64(0)
		if i < len(porsi) {
			p, _ = strconv.ParseInt(strings.TrimSpace(porsi[i]), 10, 64)
		}
		in.Items = append(in.Items, services.OrderItemIn{MenuID: mid, Porsi: p})
	}
	if err == nil {
		if id == 0 {
			var nid int64
			var no string
			if nid, no, err = a.Svc.CreatePesanan(in, a.uid(r)); err == nil {
				a.redirect(w, r, "/pesanan/"+itoa64(nid), "success", "Pesanan "+no+" tersimpan. Perubahan hanya dapat dilakukan sampai H-2 sebelum tanggal acara.")
				return
			}
		} else if err = a.Svc.UpdatePesanan(id, in, a.uid(r), r.FormValue("otorisasi") == "1", r.FormValue("alasan")); err == nil {
			a.redirect(w, r, "/pesanan/"+itoa64(id), "success", "Pesanan diperbarui, kebutuhan bahan dihitung ulang. Stok tidak dikurangi.")
			return
		}
	}
	a.pageErr(w, r, "pesanan_form.html", "pesanan", title, d, err)
}

func (a *App) pesananDetail(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	p, err := a.Svc.GetPesanan(id)
	if err != nil || p == nil {
		a.redirect(w, r, "/pesanan", "danger", "Pesanan tidak ditemukan.")
		return
	}
	mode := services.HargaRataRata
	if r.URL.Query().Get("dasar") == "terakhir" {
		mode = services.HargaTerakhir
	}
	total, rincian, eerr := a.Svc.EstimasiBiayaPesanan(id, mode)
	d := map[string]any{"P": p, "Total": total, "Rincian": rincian, "Mode": mode, "Hari": a.Svc.Today()}
	if eerr != nil {
		d["EstErr"] = a.errMsg(eerr)
	}
	a.page(w, r, "pesanan_detail.html", "pesanan", "Pesanan "+p.No, d)
}

func (a *App) pesananBatal(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "id")
	if err := a.Svc.BatalkanPesanan(id, a.uid(r), r.FormValue("otorisasi") == "1", r.FormValue("alasan")); err != nil {
		a.redirect(w, r, "/pesanan/"+itoa64(id), "danger", a.errMsg(err))
		return
	}
	a.redirect(w, r, "/pesanan/"+itoa64(id), "success", "Pesanan dibatalkan dan tidak lagi dihitung dalam kebutuhan bahan.")
}

func (a *App) pelangganPage(w http.ResponseWriter, r *http.Request) {
	rows, _ := a.Svc.ListPelanggan()
	a.page(w, r, "pelanggan.html", "pesanan", "Data Pelanggan", rows)
}

func (a *App) pelangganTambah(w http.ResponseWriter, r *http.Request) {
	if _, err := a.Svc.AddPelanggan(r.FormValue("nama"), r.FormValue("telepon"), r.FormValue("alamat"), r.FormValue("tipe")); err != nil {
		a.redirect(w, r, "/pelanggan", "danger", a.errMsg(err))
		return
	}
	a.redirect(w, r, "/pelanggan", "success", "Pelanggan ditambahkan.")
}
