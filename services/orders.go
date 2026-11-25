package services

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math/big"
	"sort"
	"strings"
)

// BatasUbahHari: perubahan pesanan boleh sampai H-2 sebelum tanggal acara.
const BatasUbahHari = 2

// BatasUbah = tanggal terakhir perubahan diperbolehkan = tanggal_acara - 2 hari (hari kalender).
func BatasUbah(tanggalAcara string) (string, error) {
	t, err := ParseDate(tanggalAcara)
	if err != nil {
		return "", err
	}
	return t.AddDate(0, 0, -BatasUbahHari).Format("2006-01-02"), nil
}

// BolehUbah: true bila hari ini <= tanggal_acara - 2 hari. Tepat pada H-2 masih boleh;
// H-1 dan H-0 ditolak. Jam tidak diperhitungkan.
func BolehUbah(hariIni, tanggalAcara string) (bool, error) {
	batas, err := BatasUbah(tanggalAcara)
	if err != nil {
		return false, err
	}
	hi, err := ParseDate(hariIni)
	if err != nil {
		return false, err
	}
	bt, _ := ParseDate(batas)
	return !hi.After(bt), nil
}

type OrderItemIn struct {
	MenuID int64
	Porsi  int64
}

type OrderIn struct {
	PelangganID                            int64
	TglPesan, TglAcara, TglProduksi, Jenis string
	Catatan                                string
	Items                                  []OrderItemIn
}

func (in *OrderIn) validate() error {
	for _, d := range []string{in.TglPesan, in.TglAcara, in.TglProduksi} {
		if _, err := ParseDate(d); err != nil {
			return UErr("Tanggal pesan, acara, dan produksi harus diisi (format YYYY-MM-DD)")
		}
	}
	if in.TglAcara < in.TglPesan {
		return UErr("Tanggal acara tidak boleh sebelum tanggal pemesanan")
	}
	if in.TglProduksi > in.TglAcara {
		return UErr("Tanggal produksi tidak boleh setelah tanggal acara")
	}
	if in.Jenis != "NASI_KOTAK" && in.Jenis != "PRASMANAN" {
		return UErr("Jenis layanan tidak valid")
	}
	if in.PelangganID <= 0 {
		return UErr("Pelanggan wajib dipilih")
	}
	if len(in.Items) == 0 {
		return UErr("Pesanan harus memuat minimal satu menu")
	}
	if len(in.Catatan) > 255 {
		return UErr("Catatan maksimal 255 karakter")
	}
	seen := map[int64]bool{}
	for _, it := range in.Items {
		if it.Porsi <= 0 {
			return UErr("Jumlah porsi harus lebih dari 0")
		}
		if seen[it.MenuID] {
			return UErr("Menu yang sama tidak boleh muncul dua kali dalam satu pesanan")
		}
		seen[it.MenuID] = true
	}
	return nil
}

type itemSnap struct {
	Menu  string `json:"menu"`
	Porsi int64  `json:"porsi"`
}
type orderSnap struct {
	Pelanggan   string     `json:"pelanggan"`
	TglPesan    string     `json:"tgl_pesan"`
	TglAcara    string     `json:"tgl_acara"`
	TglProduksi string     `json:"tgl_produksi"`
	Jenis       string     `json:"jenis"`
	Catatan     string     `json:"catatan"`
	Items       []itemSnap `json:"items"`
}

func snapOrder(q Querier, id int64) (*orderSnap, error) {
	o := &orderSnap{}
	err := q.QueryRow(`SELECT pl.nama, DATE_FORMAT(p.tanggal_pesan,'%Y-%m-%d'), DATE_FORMAT(p.tanggal_acara,'%Y-%m-%d'),
		DATE_FORMAT(p.tanggal_produksi,'%Y-%m-%d'), p.jenis_layanan, COALESCE(p.catatan,'')
		FROM pesanan p JOIN pelanggan pl ON pl.id = p.pelanggan_id WHERE p.id = ?`, id).
		Scan(&o.Pelanggan, &o.TglPesan, &o.TglAcara, &o.TglProduksi, &o.Jenis, &o.Catatan)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query("SELECT m.kode, pi.porsi FROM pesanan_item pi JOIN menu m ON m.id = pi.menu_id WHERE pi.pesanan_id = ? ORDER BY m.kode", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it itemSnap
		rows.Scan(&it.Menu, &it.Porsi)
		o.Items = append(o.Items, it)
	}
	return o, rows.Err()
}

func (o *orderSnap) JSON() string { b, _ := json.Marshal(o); return string(b) }

// CreatePesanan membuat pesanan baru. Pembuatan bukan "perubahan" sehingga tidak dibatasi H-2;
// setelah itu perubahannya tunduk pada batas H-2 dari tanggal acara.
func (s *Service) CreatePesanan(in OrderIn, userID int64) (int64, string, error) {
	if err := in.validate(); err != nil {
		return 0, "", err
	}
	var id int64
	var no string
	err := s.tx(func(tx *sql.Tx) error {
		prefix := "PSN-" + strings.ReplaceAll(in.TglPesan, "-", "") + "-"
		var n int
		if err := tx.QueryRow("SELECT COUNT(*) FROM pesanan WHERE no_pesanan LIKE ?", prefix+"%").Scan(&n); err != nil {
			return err
		}
		no = fmt.Sprintf("%s%03d", prefix, n+1)
		var cat any
		if in.Catatan != "" {
			cat = in.Catatan
		}
		r, err := tx.Exec(`INSERT INTO pesanan (no_pesanan, pelanggan_id, tanggal_pesan, tanggal_acara, tanggal_produksi, jenis_layanan, catatan, dibuat_oleh)
			VALUES (?,?,?,?,?,?,?,?)`, no, in.PelangganID, in.TglPesan, in.TglAcara, in.TglProduksi, in.Jenis, cat, userID)
		if err != nil {
			return FriendlyDBErr(err)
		}
		id, _ = r.LastInsertId()
		for _, it := range in.Items {
			if _, err := tx.Exec("INSERT INTO pesanan_item (pesanan_id, menu_id, porsi) VALUES (?,?,?)", id, it.MenuID, it.Porsi); err != nil {
				return FriendlyDBErr(err)
			}
		}
		snap, err := snapOrder(tx, id)
		if err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO pesanan_riwayat (pesanan_id, user_id, aksi, nilai_baru, alasan) VALUES (?,?,'BUAT',?,'Pesanan dibuat')", id, userID, snap.JSON())
		return err
	})
	if err != nil {
		return 0, "", err
	}
	s.recalcSafe(in.TglProduksi, userID)
	return id, no, nil
}

// recalcSafe menghitung ulang rencana bila sudah ada (idempoten; tidak membuat transaksi stok).
func (s *Service) recalcSafe(tanggal string, userID int64) {
	if _, err := s.HitungCascade(tanggal, userID, false); err != nil && !IsUserError(err) {
		fmt.Println("peringatan: hitung ulang gagal:", err)
	}
}

// CekBatasUbah memeriksa aturan H-2. Setelah batas, perubahan hanya boleh dengan otorisasi khusus
// (override) disertai alasan. Mengembalikan true bila perubahan memakai otorisasi khusus.
func (s *Service) CekBatasUbah(tglAcara string, override bool, alasan string) (bool, error) {
	ok, err := BolehUbah(s.Today(), tglAcara)
	if err != nil {
		return false, err
	}
	if ok {
		return false, nil
	}
	batas, _ := BatasUbah(tglAcara)
	if override {
		if strings.TrimSpace(alasan) == "" {
			return false, UErr("Alasan otorisasi khusus wajib diisi")
		}
		return true, nil
	}
	return false, UErr("Perubahan ditolak: batas perubahan pesanan adalah H-%d (%s) sebelum tanggal acara %s, sedangkan hari ini %s. "+
		"Perubahan setelah batas hanya dapat dilakukan dengan otorisasi khusus beserta alasan.", BatasUbahHari, batas, tglAcara, s.Today())
}

// UpdatePesanan mengubah pesanan dan menghitung ulang rencana yang terdampak.
func (s *Service) UpdatePesanan(id int64, in OrderIn, userID int64, override bool, alasan string) error {
	if err := in.validate(); err != nil {
		return err
	}
	var oldProd string
	err := s.tx(func(tx *sql.Tx) error {
		var status, tglAcara string
		err := tx.QueryRow("SELECT status, DATE_FORMAT(tanggal_acara,'%Y-%m-%d'), DATE_FORMAT(tanggal_produksi,'%Y-%m-%d') FROM pesanan WHERE id = ? FOR UPDATE", id).Scan(&status, &tglAcara, &oldProd)
		if err == sql.ErrNoRows {
			return UErr("Pesanan tidak ditemukan")
		}
		if err != nil {
			return err
		}
		if status != "DIKONFIRMASI" {
			return UErr("Pesanan berstatus %s tidak dapat diubah", status)
		}
		// batas dihitung dari tanggal acara yang TERSIMPAN (bukan yang baru diinput)
		khusus, err := s.CekBatasUbah(tglAcara, override, alasan)
		if err != nil {
			return err
		}
		before, err := snapOrder(tx, id)
		if err != nil {
			return err
		}
		var cat any
		if in.Catatan != "" {
			cat = in.Catatan
		}
		if _, err := tx.Exec(`UPDATE pesanan SET pelanggan_id=?, tanggal_pesan=?, tanggal_acara=?, tanggal_produksi=?, jenis_layanan=?, catatan=? WHERE id=?`,
			in.PelangganID, in.TglPesan, in.TglAcara, in.TglProduksi, in.Jenis, cat, id); err != nil {
			return FriendlyDBErr(err)
		}
		if _, err := tx.Exec("DELETE FROM pesanan_item WHERE pesanan_id = ?", id); err != nil {
			return err
		}
		for _, it := range in.Items {
			if _, err := tx.Exec("INSERT INTO pesanan_item (pesanan_id, menu_id, porsi) VALUES (?,?,?)", id, it.MenuID, it.Porsi); err != nil {
				return FriendlyDBErr(err)
			}
		}
		after, err := snapOrder(tx, id)
		if err != nil {
			return err
		}
		if before.JSON() == after.JSON() {
			return UErr("Tidak ada perubahan yang disimpan")
		}
		var als any
		if strings.TrimSpace(alasan) != "" {
			als = strings.TrimSpace(alasan)
		}
		_, err = tx.Exec("INSERT INTO pesanan_riwayat (pesanan_id, user_id, aksi, nilai_lama, nilai_baru, alasan, otorisasi_khusus) VALUES (?,?,'UBAH',?,?,?,?)",
			id, userID, before.JSON(), after.JSON(), als, khusus)
		return err
	})
	if err != nil {
		return err
	}
	// Hitung ulang rencana tanggal lama dan baru. Hanya memperbarui perencanaan/reservasi;
	// tidak ada transaksi stok yang dibuat.
	s.recalcSafe(oldProd, userID)
	if in.TglProduksi != oldProd {
		s.recalcSafe(in.TglProduksi, userID)
	}
	return nil
}

// BatalkanPesanan: status DIBATALKAN (tidak ikut perhitungan), tunduk pada batas H-2 yang sama.
func (s *Service) BatalkanPesanan(id int64, userID int64, override bool, alasan string) error {
	if strings.TrimSpace(alasan) == "" {
		return UErr("Alasan pembatalan wajib diisi")
	}
	var prod string
	err := s.tx(func(tx *sql.Tx) error {
		var status, tglAcara string
		err := tx.QueryRow("SELECT status, DATE_FORMAT(tanggal_acara,'%Y-%m-%d'), DATE_FORMAT(tanggal_produksi,'%Y-%m-%d') FROM pesanan WHERE id = ? FOR UPDATE", id).Scan(&status, &tglAcara, &prod)
		if err == sql.ErrNoRows {
			return UErr("Pesanan tidak ditemukan")
		}
		if err != nil {
			return err
		}
		if status != "DIKONFIRMASI" {
			return UErr("Pesanan berstatus %s tidak dapat dibatalkan", status)
		}
		khusus, err := s.CekBatasUbah(tglAcara, override, alasan)
		if err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE pesanan SET status='DIBATALKAN' WHERE id=?", id); err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO pesanan_riwayat (pesanan_id, user_id, aksi, nilai_lama, nilai_baru, alasan, otorisasi_khusus) VALUES (?,?,'BATAL','DIKONFIRMASI','DIBATALKAN',?,?)",
			id, userID, strings.TrimSpace(alasan), khusus)
		return err
	})
	if err != nil {
		return err
	}
	s.recalcSafe(prod, userID)
	return nil
}

type PesananRow struct {
	ID                                             int64
	No, Pelanggan, TglPesan, TglAcara, TglProduksi string
	Jenis, Status, Catatan, BatasUbah              string
	TotalPorsi                                     int64
	Terkunci                                       bool
}

func (s *Service) ListPesanan(status, dari, sampai, cari string) ([]PesananRow, error) {
	q := `SELECT p.id, p.no_pesanan, pl.nama, DATE_FORMAT(p.tanggal_pesan,'%Y-%m-%d'), DATE_FORMAT(p.tanggal_acara,'%Y-%m-%d'),
		DATE_FORMAT(p.tanggal_produksi,'%Y-%m-%d'), p.jenis_layanan, p.status, COALESCE(p.catatan,''),
		(SELECT COALESCE(SUM(porsi),0) FROM pesanan_item WHERE pesanan_id = p.id)
		FROM pesanan p JOIN pelanggan pl ON pl.id = p.pelanggan_id WHERE 1=1`
	var args []any
	if status != "" {
		q += " AND p.status = ?"
		args = append(args, status)
	}
	if dari != "" {
		q += " AND p.tanggal_acara >= ?"
		args = append(args, dari)
	}
	if sampai != "" {
		q += " AND p.tanggal_acara <= ?"
		args = append(args, sampai)
	}
	if cari != "" {
		q += " AND (p.no_pesanan LIKE ? OR pl.nama LIKE ?)"
		args = append(args, "%"+cari+"%", "%"+cari+"%")
	}
	rows, err := s.DB.Query(q+" ORDER BY p.tanggal_acara DESC, p.id DESC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PesananRow
	for rows.Next() {
		var r PesananRow
		if err := rows.Scan(&r.ID, &r.No, &r.Pelanggan, &r.TglPesan, &r.TglAcara, &r.TglProduksi, &r.Jenis, &r.Status, &r.Catatan, &r.TotalPorsi); err != nil {
			return nil, err
		}
		s.decorate(&r)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Service) decorate(r *PesananRow) {
	r.BatasUbah, _ = BatasUbah(r.TglAcara)
	ok, _ := BolehUbah(s.Today(), r.TglAcara)
	r.Terkunci = !ok
}

type PesananItemRow struct {
	MenuID     int64
	Kode, Nama string
	Porsi      int64
	HargaJual  string
}

type RiwayatRow struct {
	Waktu, User, Aksi, Alasan, Ringkasan string
	Khusus                               bool
}

type PesananDetail struct {
	PesananRow
	PelangganID int64
	Items       []PesananItemRow
	Riwayat     []RiwayatRow
}

func (s *Service) GetPesanan(id int64) (*PesananDetail, error) {
	d := &PesananDetail{}
	err := s.DB.QueryRow(`SELECT p.id, p.no_pesanan, p.pelanggan_id, pl.nama, DATE_FORMAT(p.tanggal_pesan,'%Y-%m-%d'), DATE_FORMAT(p.tanggal_acara,'%Y-%m-%d'),
		DATE_FORMAT(p.tanggal_produksi,'%Y-%m-%d'), p.jenis_layanan, p.status, COALESCE(p.catatan,'')
		FROM pesanan p JOIN pelanggan pl ON pl.id = p.pelanggan_id WHERE p.id = ?`, id).
		Scan(&d.ID, &d.No, &d.PelangganID, &d.Pelanggan, &d.TglPesan, &d.TglAcara, &d.TglProduksi, &d.Jenis, &d.Status, &d.Catatan)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s.decorate(&d.PesananRow)
	rows, err := s.DB.Query(`SELECT m.id, m.kode, m.nama, pi.porsi, COALESCE(m.harga_jual,'') FROM pesanan_item pi JOIN menu m ON m.id = pi.menu_id
		WHERE pi.pesanan_id = ? ORDER BY m.kode`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var it PesananItemRow
		rows.Scan(&it.MenuID, &it.Kode, &it.Nama, &it.Porsi, &it.HargaJual)
		d.TotalPorsi += it.Porsi
		d.Items = append(d.Items, it)
	}
	rows.Close()
	rr, err := s.DB.Query(`SELECT DATE_FORMAT(r.waktu,'%Y-%m-%d %H:%i'), u.nama, r.aksi, COALESCE(r.alasan,''), COALESCE(r.nilai_lama,''), COALESCE(r.nilai_baru,''), r.otorisasi_khusus
		FROM pesanan_riwayat r JOIN users u ON u.id = r.user_id WHERE r.pesanan_id = ? ORDER BY r.id DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rr.Close()
	for rr.Next() {
		var h RiwayatRow
		var lama, baru string
		rr.Scan(&h.Waktu, &h.User, &h.Aksi, &h.Alasan, &lama, &baru, &h.Khusus)
		h.Ringkasan = ringkasDiff(lama, baru)
		d.Riwayat = append(d.Riwayat, h)
	}
	return d, rr.Err()
}

func ringkasDiff(lama, baru string) string {
	var a, b orderSnap
	if json.Unmarshal([]byte(lama), &a) != nil || json.Unmarshal([]byte(baru), &b) != nil {
		if lama != "" {
			return lama + " → " + baru
		}
		return baru
	}
	var parts []string
	if a.Pelanggan != b.Pelanggan {
		parts = append(parts, fmt.Sprintf("pelanggan %s → %s", a.Pelanggan, b.Pelanggan))
	}
	if a.TglAcara != b.TglAcara {
		parts = append(parts, fmt.Sprintf("tgl acara %s → %s", a.TglAcara, b.TglAcara))
	}
	if a.TglProduksi != b.TglProduksi {
		parts = append(parts, fmt.Sprintf("tgl produksi %s → %s", a.TglProduksi, b.TglProduksi))
	}
	if a.TglPesan != b.TglPesan {
		parts = append(parts, fmt.Sprintf("tgl pesan %s → %s", a.TglPesan, b.TglPesan))
	}
	if a.Jenis != b.Jenis {
		parts = append(parts, fmt.Sprintf("layanan %s → %s", a.Jenis, b.Jenis))
	}
	am, bm := map[string]int64{}, map[string]int64{}
	for _, i := range a.Items {
		am[i.Menu] = i.Porsi
	}
	for _, i := range b.Items {
		bm[i.Menu] = i.Porsi
	}
	keys := map[string]bool{}
	for k := range am {
		keys[k] = true
	}
	for k := range bm {
		keys[k] = true
	}
	var ks []string
	for k := range keys {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	for _, k := range ks {
		if am[k] != bm[k] {
			parts = append(parts, fmt.Sprintf("%s: %d → %d porsi", k, am[k], bm[k]))
		}
	}
	if a.Catatan != b.Catatan {
		parts = append(parts, "catatan diubah")
	}
	return strings.Join(parts, "; ")
}

type EstimasiBahan struct {
	Kode, Nama, Satuan, Qty, HargaSatuan, Biaya string
}

// EstimasiBiayaPesanan = total biaya BAHAN BAKU untuk satu pesanan (dasar harga dipilih) beserta rinciannya.
func (s *Service) EstimasiBiayaPesanan(id int64, mode string) (string, []EstimasiBahan, error) {
	g, err := LoadGraph(s.DB)
	if err != nil {
		return "", nil, err
	}
	rows, err := s.DB.Query("SELECT menu_id, porsi FROM pesanan_item WHERE pesanan_id = ?", id)
	if err != nil {
		return "", nil, err
	}
	mp := map[int64]*big.Rat{}
	for rows.Next() {
		var m, p int64
		rows.Scan(&m, &p)
		mp[m] = ri(p)
	}
	rows.Close()
	need, err := g.ExplodeMenus(mp)
	if err != nil {
		return "", nil, err
	}
	var ids []int64
	for bid := range need {
		ids = append(ids, bid)
	}
	sort.Slice(ids, func(i, j int) bool { return g.Bahan[ids[i]].Kode < g.Bahan[ids[j]].Kode })
	total := rz()
	var out []EstimasiBahan
	for _, bid := range ids {
		b := g.Bahan[bid]
		pr := b.PriceUnit(mode)
		cost := mul(need[bid], pr)
		total = add(total, cost)
		out = append(out, EstimasiBahan{b.Kode, b.Nama, b.SatuanDasar, Fmt(need[bid], 2), Fmt(pr, 4), Fmt(cost, 2)})
	}
	return Fmt(total, 2), out, nil
}

type Pelanggan struct {
	ID                          int64
	Nama, Telepon, Alamat, Tipe string
}

func (s *Service) ListPelanggan() ([]Pelanggan, error) {
	rows, err := s.DB.Query("SELECT id, nama, COALESCE(telepon,''), COALESCE(alamat,''), tipe FROM pelanggan ORDER BY nama")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Pelanggan
	for rows.Next() {
		var p Pelanggan
		rows.Scan(&p.ID, &p.Nama, &p.Telepon, &p.Alamat, &p.Tipe)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Service) AddPelanggan(nama, telp, alamat, tipe string) (int64, error) {
	nama = strings.TrimSpace(nama)
	if nama == "" || len(nama) > 100 {
		return 0, UErr("Nama pelanggan wajib diisi (maksimal 100 karakter)")
	}
	if tipe != "KANTOR" && tipe != "KELUARGA" {
		tipe = "KELUARGA"
	}
	r, err := s.DB.Exec("INSERT INTO pelanggan (nama, telepon, alamat, tipe) VALUES (?,?,?,?)", nama, telp, alamat, tipe)
	if err != nil {
		return 0, FriendlyDBErr(err)
	}
	return r.LastInsertId()
}

// PesananByProduksi: pesanan (non-batal) yang dijadwalkan diproduksi pada suatu tanggal.
func (s *Service) PesananByProduksi(tanggal string) ([]PesananRow, error) {
	all, err := s.ListPesanan("", "", "", "")
	if err != nil {
		return nil, err
	}
	var out []PesananRow
	for _, p := range all {
		if p.TglProduksi == tanggal && p.Status != "DIBATALKAN" {
			out = append(out, p)
		}
	}
	return out, nil
}
