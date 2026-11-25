package services

import (
	"database/sql"
	"fmt"
	"math/big"
	"strings"
)

// ---------- Bahan ----------

type BahanRow struct {
	ID                                             int64
	Kode, Nama, Kategori, SatuanDasar, SatuanBeli  string
	IsiKemasan, Densitas, Stok, Minimum, HargaRata string
	HargaKemasan, TglHarga                         string
	Aktif, Rendah                                  bool
}

const bahanSelect = `SELECT b.id, b.kode, b.nama, b.kategori, b.satuan_dasar, b.satuan_beli, b.isi_kemasan, COALESCE(b.densitas,''),
	b.stok_saldo, b.stok_minimum, b.harga_rata, COALESCE(h.harga_kemasan,0), COALESCE(DATE_FORMAT(h.tanggal_berlaku,'%Y-%m-%d'),''), b.aktif
	FROM bahan b LEFT JOIN v_harga_terakhir h ON h.bahan_id = b.id`

func scanBahan(sc interface{ Scan(...any) error }) (BahanRow, error) {
	var r BahanRow
	err := sc.Scan(&r.ID, &r.Kode, &r.Nama, &r.Kategori, &r.SatuanDasar, &r.SatuanBeli, &r.IsiKemasan, &r.Densitas,
		&r.Stok, &r.Minimum, &r.HargaRata, &r.HargaKemasan, &r.TglHarga, &r.Aktif)
	r.Rendah = R(r.Stok).Cmp(R(r.Minimum)) < 0
	return r, err
}

func (s *Service) ListBahan(cari, kategori, status string) ([]BahanRow, error) {
	q := bahanSelect + " WHERE 1=1"
	var args []any
	if cari != "" {
		q += " AND (b.kode LIKE ? OR b.nama LIKE ?)"
		args = append(args, "%"+cari+"%", "%"+cari+"%")
	}
	if kategori != "" {
		q += " AND b.kategori = ?"
		args = append(args, kategori)
	}
	switch status {
	case "nonaktif":
		q += " AND b.aktif = 0"
	case "semua":
	default:
		q += " AND b.aktif = 1"
	}
	rows, err := s.DB.Query(q+" ORDER BY b.kode", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BahanRow
	for rows.Next() {
		r, err := scanBahan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Service) GetBahan(id int64) (*BahanRow, error) {
	r, err := scanBahan(s.DB.QueryRow(bahanSelect+" WHERE b.id = ?", id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return &r, err
}

func (s *Service) ListKategori() ([]string, error) {
	rows, err := s.DB.Query("SELECT DISTINCT kategori FROM bahan ORDER BY kategori")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k string
		rows.Scan(&k)
		out = append(out, k)
	}
	return out, rows.Err()
}

type HargaRow struct {
	Tanggal, Harga, Sumber, Pembelian, User, Waktu string
	BahanKode, BahanNama, SatuanBeli               string
}

// RiwayatHarga: seluruh perubahan harga (bahanID=0 untuk semua bahan), terbaru dahulu.
func (s *Service) RiwayatHarga(bahanID int64, dari, sampai string) ([]HargaRow, error) {
	q := `SELECT DATE_FORMAT(h.tanggal_berlaku,'%Y-%m-%d'), h.harga_kemasan, h.sumber, COALESCE(p.no_pembelian,''), COALESCE(u.nama,''),
		DATE_FORMAT(h.dibuat_pada,'%Y-%m-%d %H:%i'), b.kode, b.nama, b.satuan_beli
		FROM bahan_riwayat_harga h JOIN bahan b ON b.id = h.bahan_id LEFT JOIN pembelian p ON p.id = h.pembelian_id
		LEFT JOIN users u ON u.id = h.dibuat_oleh WHERE 1=1`
	var args []any
	if bahanID > 0 {
		q += " AND h.bahan_id = ?"
		args = append(args, bahanID)
	}
	if dari != "" {
		q += " AND h.tanggal_berlaku >= ?"
		args = append(args, dari)
	}
	if sampai != "" {
		q += " AND h.tanggal_berlaku <= ?"
		args = append(args, sampai)
	}
	rows, err := s.DB.Query(q+" ORDER BY h.tanggal_berlaku DESC, h.id DESC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HargaRow
	for rows.Next() {
		var r HargaRow
		if err := rows.Scan(&r.Tanggal, &r.Harga, &r.Sumber, &r.Pembelian, &r.User, &r.Waktu, &r.BahanKode, &r.BahanNama, &r.SatuanBeli); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Service) ListUnits() ([]Unit, error) {
	um, err := LoadUnits(s.DB)
	if err != nil {
		return nil, err
	}
	var out []Unit
	for _, u := range um {
		out = append(out, u)
	}
	for i := 1; i < len(out); i++ { // urut dimensi lalu faktor
		for j := i; j > 0 && (out[j].Dimensi < out[j-1].Dimensi || (out[j].Dimensi == out[j-1].Dimensi && out[j].Faktor.Cmp(out[j-1].Faktor) < 0)); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out, nil
}

// KonversiSatuan: alat bantu konversi (tampilan) dengan aturan yang sama dengan resep.
func (s *Service) KonversiSatuan(qty *big.Rat, from, to string, bahanID int64) (string, error) {
	um, err := LoadUnits(s.DB)
	if err != nil {
		return "", err
	}
	var dens *big.Rat
	if bahanID > 0 {
		var d sql.NullString
		s.DB.QueryRow("SELECT densitas FROM bahan WHERE id=?", bahanID).Scan(&d)
		dens = nullR(d)
	}
	r, err := um.ToUnit(qty, from, to, dens)
	if err != nil {
		return "", err
	}
	return Fmt(r, 4), nil
}

// ---------- Menu & komponen ----------

type MenuRow struct {
	ID                           int64
	Kode, Nama, Jenis, HargaJual string
	Versi, JumlahKomponen        int
	Aktif                        bool
}

func (s *Service) ListMenu() ([]MenuRow, error) {
	rows, err := s.DB.Query(`SELECT m.id, m.kode, m.nama, m.jenis_layanan, COALESCE(m.harga_jual,''), m.versi, m.aktif,
		(SELECT COUNT(*) FROM menu_item WHERE menu_id = m.id) FROM menu m ORDER BY m.kode`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MenuRow
	for rows.Next() {
		var r MenuRow
		if err := rows.Scan(&r.ID, &r.Kode, &r.Nama, &r.Jenis, &r.HargaJual, &r.Versi, &r.Aktif, &r.JumlahKomponen); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type ItemRow struct {
	ID, RefID            int64
	Kode, Nama, Qty, Sat string
	Jenis                string // BAHAN | KOMPONEN
}

type TreeLine struct {
	Depth                int
	Kode, Nama, Qty, Sat string
	Jenis                string
}

type VersiRow struct {
	Versi          int
	Waktu, Catatan string
	User           string
}

type MenuDetail struct {
	MenuRow
	Items   []ItemRow
	Riwayat []VersiRow
	Tree    []TreeLine
}

func (s *Service) GetMenu(id int64) (*MenuDetail, error) {
	d := &MenuDetail{}
	err := s.DB.QueryRow(`SELECT m.id, m.kode, m.nama, m.jenis_layanan, COALESCE(m.harga_jual,''), m.versi, m.aktif FROM menu m WHERE m.id = ?`, id).
		Scan(&d.ID, &d.Kode, &d.Nama, &d.Jenis, &d.HargaJual, &d.Versi, &d.Aktif)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(`SELECT i.id, k.id, k.kode, k.nama, i.qty, i.satuan FROM menu_item i JOIN komponen k ON k.id = i.komponen_id WHERE i.menu_id = ? ORDER BY i.id`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var it ItemRow
		rows.Scan(&it.ID, &it.RefID, &it.Kode, &it.Nama, &it.Qty, &it.Sat)
		it.Jenis = "KOMPONEN"
		d.Items = append(d.Items, it)
	}
	rows.Close()
	d.JumlahKomponen = len(d.Items)
	g, err := LoadGraph(s.DB)
	if err != nil {
		return nil, err
	}
	for _, it := range d.Items {
		d.Tree = append(d.Tree, TreeLine{0, it.Kode, it.Nama, trimQty(it.Qty), it.Sat, "KOMPONEN"})
		d.Tree = append(d.Tree, g.tree(it.RefID, 1)...)
	}
	d.Riwayat, err = s.riwayatResep("MENU", id)
	return d, err
}

// tree menguraikan isi sebuah komponen secara rekursif (depth-first) untuk ditampilkan.
func (g *Graph) tree(kompID int64, depth int) []TreeLine {
	var out []TreeLine
	k := g.Komp[kompID]
	if k == nil || depth > 12 {
		return out
	}
	for _, l := range k.Items {
		if l.BahanID != 0 {
			b := g.Bahan[l.BahanID]
			out = append(out, TreeLine{depth, b.Kode, b.Nama, trimQty(Fmt(l.Qty, 4)), l.Unit, "BAHAN"})
		} else {
			sk := g.Komp[l.SubID]
			out = append(out, TreeLine{depth, sk.Kode, sk.Nama, trimQty(Fmt(l.Qty, 4)), l.Unit, "KOMPONEN"})
			out = append(out, g.tree(l.SubID, depth+1)...)
		}
	}
	return out
}

func trimQty(s string) string {
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

func (s *Service) riwayatResep(jenis string, id int64) ([]VersiRow, error) {
	rows, err := s.DB.Query(`SELECT r.versi, DATE_FORMAT(r.waktu,'%Y-%m-%d %H:%i'), COALESCE(r.catatan,''), COALESCE(u.nama,'')
		FROM resep_riwayat r LEFT JOIN users u ON u.id = r.user_id WHERE r.jenis = ? AND r.ref_id = ? ORDER BY r.id DESC LIMIT 30`, jenis, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VersiRow
	for rows.Next() {
		var v VersiRow
		rows.Scan(&v.Versi, &v.Waktu, &v.Catatan, &v.User)
		out = append(out, v)
	}
	return out, rows.Err()
}

type KomponenRow struct {
	ID                                  int64
	Kode, Nama, SatuanHasil, Yield, Cat string
	Versi, JumlahPakai                  int
	Aktif                               bool
}

func (s *Service) ListKomponen() ([]KomponenRow, error) {
	rows, err := s.DB.Query(`SELECT k.id, k.kode, k.nama, k.satuan_hasil, k.yield_qty, COALESCE(k.catatan,''), k.versi, k.aktif,
		(SELECT COUNT(*) FROM menu_item WHERE komponen_id = k.id) + (SELECT COUNT(*) FROM komponen_item WHERE sub_komponen_id = k.id)
		FROM komponen k ORDER BY k.kode`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []KomponenRow
	for rows.Next() {
		var r KomponenRow
		if err := rows.Scan(&r.ID, &r.Kode, &r.Nama, &r.SatuanHasil, &r.Yield, &r.Cat, &r.Versi, &r.Aktif, &r.JumlahPakai); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type KomponenDetail struct {
	KomponenRow
	Items    []ItemRow
	Tree     []TreeLine
	DipakaiO []string
	Riwayat  []VersiRow
}

func (s *Service) GetKomponen(id int64) (*KomponenDetail, error) {
	d := &KomponenDetail{}
	err := s.DB.QueryRow(`SELECT id, kode, nama, satuan_hasil, yield_qty, COALESCE(catatan,''), versi, aktif FROM komponen WHERE id = ?`, id).
		Scan(&d.ID, &d.Kode, &d.Nama, &d.SatuanHasil, &d.Yield, &d.Cat, &d.Versi, &d.Aktif)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.Query(`SELECT i.id, COALESCE(b.id, k.id), COALESCE(b.kode, k.kode), COALESCE(b.nama, k.nama), i.qty, i.satuan, IF(i.bahan_id IS NULL,'KOMPONEN','BAHAN')
		FROM komponen_item i LEFT JOIN bahan b ON b.id = i.bahan_id LEFT JOIN komponen k ON k.id = i.sub_komponen_id WHERE i.komponen_id = ? ORDER BY i.id`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var it ItemRow
		rows.Scan(&it.ID, &it.RefID, &it.Kode, &it.Nama, &it.Qty, &it.Sat, &it.Jenis)
		d.Items = append(d.Items, it)
	}
	rows.Close()
	g, err := LoadGraph(s.DB)
	if err != nil {
		return nil, err
	}
	d.Tree = g.tree(id, 0)
	pr, err := s.DB.Query(`SELECT CONCAT('Menu ', m.kode, ' – ', m.nama) FROM menu_item i JOIN menu m ON m.id = i.menu_id WHERE i.komponen_id = ?
		UNION ALL SELECT CONCAT('Komponen ', k.kode, ' – ', k.nama) FROM komponen_item i JOIN komponen k ON k.id = i.komponen_id WHERE i.sub_komponen_id = ?`, id, id)
	if err != nil {
		return nil, err
	}
	for pr.Next() {
		var t string
		pr.Scan(&t)
		d.DipakaiO = append(d.DipakaiO, t)
	}
	pr.Close()
	d.JumlahPakai = len(d.DipakaiO)
	d.Riwayat, err = s.riwayatResep("KOMPONEN", id)
	return d, err
}

// ---------- Dashboard ----------

type DashboardData struct {
	PesananAktif, PorsiAktif int64
	BahanPerluBeli           int
	TanggalRencana           string
	NilaiPersediaan          string
	Mendatang                []PesananRow
	StokMenipis              []StokRow
	PorsiPerTanggal          []struct {
		Tanggal string
		Porsi   int64
	}
}

func (s *Service) Dashboard() (*DashboardData, error) {
	d := &DashboardData{}
	today := s.Today()
	err := s.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM((SELECT SUM(porsi) FROM pesanan_item WHERE pesanan_id = p.id)),0)
		FROM pesanan p WHERE p.status='DIKONFIRMASI' AND p.tanggal_produksi >= ?`, today).Scan(&d.PesananAktif, &d.PorsiAktif)
	if err != nil {
		return nil, err
	}
	// rencana terdekat yang sudah dihitung: jumlah bahan yang perlu dibeli
	var pid sql.NullInt64
	var tgl sql.NullString
	s.DB.QueryRow(`SELECT id, DATE_FORMAT(tanggal_produksi,'%Y-%m-%d') FROM produksi WHERE status='RENCANA' AND dihitung_pada IS NOT NULL AND tanggal_produksi >= ?
		ORDER BY tanggal_produksi LIMIT 1`, today).Scan(&pid, &tgl)
	if pid.Valid {
		d.TanggalRencana = tgl.String
		s.DB.QueryRow("SELECT COUNT(*) FROM produksi_kebutuhan WHERE produksi_id=? AND jml_kemasan>0", pid.Int64).Scan(&d.BahanPerluBeli)
	}
	stok, total, err := s.ListStok()
	if err != nil {
		return nil, err
	}
	d.NilaiPersediaan = total
	for _, r := range stok {
		if r.Rendah {
			d.StokMenipis = append(d.StokMenipis, r)
		}
	}
	all, err := s.ListPesanan("DIKONFIRMASI", today, "", "")
	if err != nil {
		return nil, err
	}
	// terdekat dahulu
	for i, j := 0, len(all)-1; i < j; i, j = i+1, j-1 {
		all[i], all[j] = all[j], all[i]
	}
	if len(all) > 6 {
		d.Mendatang = all[:6]
	} else {
		d.Mendatang = all
	}
	rows, err := s.DB.Query(`SELECT DATE_FORMAT(p.tanggal_produksi,'%Y-%m-%d'), SUM(pi.porsi) FROM pesanan p JOIN pesanan_item pi ON pi.pesanan_id = p.id
		WHERE p.status='DIKONFIRMASI' AND p.tanggal_produksi >= ? GROUP BY p.tanggal_produksi ORDER BY p.tanggal_produksi LIMIT 8`, today)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var x struct {
			Tanggal string
			Porsi   int64
		}
		rows.Scan(&x.Tanggal, &x.Porsi)
		d.PorsiPerTanggal = append(d.PorsiPerTanggal, x)
	}
	return d, rows.Err()
}

// ---------- Laporan pemakaian aktual vs rencana ----------

type PemakaianRow struct {
	Kode, Nama, Satuan                      string
	Rencana, Aktual, Selisih, Persen        string
	BiayaRencana, BiayaAktual, SelisihBiaya string
	Ket                                     string // LEBIH | KURANG | SESUAI
}

type PemakaianLaporan struct {
	Tanggal, Status       string
	Rows                  []PemakaianRow
	TotalBiayaRencana     string
	TotalBiayaAktual      string
	TotalSelisihBiaya     string
	Lebih, Kurang, Sesuai int
}

// LaporanPemakaian membandingkan rencana (kebutuhan kotor) dengan pemakaian aktual yang tercatat,
// beserta selisih kuantitas dan biayanya (memakai harga rata-rata saat pemakaian dicatat).
func (s *Service) LaporanPemakaian(tanggal string) (*PemakaianLaporan, error) {
	p, err := s.GetProduksi(tanggal)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, nil
	}
	out := &PemakaianLaporan{Tanggal: tanggal, Status: p.Status}
	rows, err := s.DB.Query(`SELECT b.kode, b.nama, b.satuan_dasar, u.qty_rencana, u.qty_aktual, COALESCE(t.harga_satuan, b.harga_rata)
		FROM produksi_pemakaian u JOIN bahan b ON b.id = u.bahan_id LEFT JOIN transaksi_stok t ON t.id = u.transaksi_stok_id
		WHERE u.produksi_id = ? ORDER BY b.kode`, p.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tr, ta := rz(), rz()
	for rows.Next() {
		var r PemakaianRow
		var ren, akt, hrg string
		if err := rows.Scan(&r.Kode, &r.Nama, &r.Satuan, &ren, &akt, &hrg); err != nil {
			return nil, err
		}
		rr, aa, hh := R(ren), R(akt), R(hrg)
		sel := sub(aa, rr)
		r.Rencana, r.Aktual, r.Selisih = Fmt(rr, 2), Fmt(aa, 2), Fmt(sel, 2)
		if rr.Sign() > 0 {
			r.Persen = Fmt(mul(div(sel, rr), ri(100)), 1)
		}
		cr, ca := mul(rr, hh), mul(aa, hh)
		r.BiayaRencana, r.BiayaAktual, r.SelisihBiaya = Fmt(cr, 2), Fmt(ca, 2), Fmt(sub(ca, cr), 2)
		tr, ta = add(tr, cr), add(ta, ca)
		switch {
		case sel.Sign() > 0:
			r.Ket = "LEBIH"
			out.Lebih++
		case sel.Sign() < 0:
			r.Ket = "KURANG"
			out.Kurang++
		default:
			r.Ket = "SESUAI"
			out.Sesuai++
		}
		out.Rows = append(out.Rows, r)
	}
	out.TotalBiayaRencana, out.TotalBiayaAktual, out.TotalSelisihBiaya = Fmt(tr, 2), Fmt(ta, 2), Fmt(sub(ta, tr), 2)
	return out, rows.Err()
}

// TanggalProduksiSelesai: daftar tanggal produksi yang sudah dicatat pemakaiannya (untuk pilihan laporan).
func (s *Service) TanggalProduksiSelesai() ([]string, error) {
	rows, err := s.DB.Query("SELECT DATE_FORMAT(tanggal_produksi,'%Y-%m-%d') FROM produksi WHERE status='SELESAI' ORDER BY tanggal_produksi DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		rows.Scan(&t)
		out = append(out, t)
	}
	return out, rows.Err()
}

var _ = fmt.Sprint
