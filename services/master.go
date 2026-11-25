package services

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math/big"
	"strings"

	"github.com/go-sql-driver/mysql"
)

// FriendlyDBErr menerjemahkan kesalahan constraint MySQL menjadi pesan yang bisa dipahami pengguna.
func FriendlyDBErr(err error) error {
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		switch me.Number {
		case 1062:
			return UErr("Data duplikat: kode/nama/kombinasi tersebut sudah ada")
		case 1451:
			return UErr("Data tidak dapat dihapus/diubah karena masih dipakai data lain")
		case 1452:
			return UErr("Data rujukan tidak valid")
		case 3819, 4025:
			return UErr("Nilai yang dimasukkan melanggar aturan data (mis. jumlah harus > 0)")
		}
	}
	return err
}

// ---------- Satuan ----------

func (s *Service) AddUnit(kode, nama, dimensi string, faktor *big.Rat) error {
	kode, nama = strings.TrimSpace(kode), strings.TrimSpace(nama)
	if kode == "" || nama == "" || len(kode) > 10 {
		return UErr("Kode (maksimal 10 karakter) dan nama satuan wajib diisi")
	}
	if dimensi != "MASSA" && dimensi != "VOLUME" && dimensi != "JUMLAH" {
		return UErr("Dimensi satuan tidak valid")
	}
	if faktor == nil || faktor.Sign() <= 0 {
		return UErr("Faktor konversi harus lebih dari 0")
	}
	_, err := s.DB.Exec("INSERT INTO units (kode, nama, dimensi, faktor_dasar) VALUES (?,?,?,?)", kode, nama, dimensi, Fmt(faktor, 6))
	return FriendlyDBErr(err)
}

func (s *Service) DeleteUnit(kode string) error {
	var n int
	s.DB.QueryRow(`SELECT (SELECT COUNT(*) FROM bahan WHERE satuan_dasar=?) + (SELECT COUNT(*) FROM komponen WHERE satuan_hasil=?)
		+ (SELECT COUNT(*) FROM komponen_item WHERE satuan=?) + (SELECT COUNT(*) FROM menu_item WHERE satuan=?)`, kode, kode, kode, kode).Scan(&n)
	if n > 0 {
		return UErr("Satuan %s masih dipakai oleh bahan atau resep dan tidak dapat dihapus", kode)
	}
	_, err := s.DB.Exec("DELETE FROM units WHERE kode = ?", kode)
	return FriendlyDBErr(err)
}

// ---------- Bahan baku ----------

type BahanIn struct {
	Kode, Nama, Kategori, SatuanDasar, SatuanBeli string
	IsiKemasan, Densitas, StokMin                 *big.Rat // Densitas boleh nil
	HargaKemasan, StokAwal                        *big.Rat // hanya saat pembuatan
	Aktif                                         bool
}

func (in *BahanIn) validate(um UnitMap) error {
	in.Kode, in.Nama = strings.TrimSpace(in.Kode), strings.TrimSpace(in.Nama)
	in.Kategori, in.SatuanBeli = strings.TrimSpace(in.Kategori), strings.TrimSpace(in.SatuanBeli)
	if in.Kode == "" || in.Nama == "" || in.SatuanBeli == "" || in.Kategori == "" {
		return UErr("Kode, nama, kategori, dan satuan pembelian wajib diisi")
	}
	if len(in.Kode) > 20 || len(in.Nama) > 100 || len(in.Kategori) > 40 || len(in.SatuanBeli) > 30 {
		return UErr("Salah satu isian terlalu panjang")
	}
	u, ok := um[in.SatuanDasar]
	if !ok {
		return UErr("Satuan dasar tidak dikenal")
	}
	if u.Faktor.Cmp(ri(1)) != 0 {
		return UErr("Satuan dasar harus berupa satuan dasar dimensi (g, mL, pcs, butir); %s bukan satuan dasar", in.SatuanDasar)
	}
	if in.IsiKemasan == nil || in.IsiKemasan.Sign() <= 0 {
		return UErr("Isi per kemasan harus lebih dari 0 (dalam satuan dasar)")
	}
	if in.Densitas != nil && in.Densitas.Sign() <= 0 {
		return UErr("Densitas harus lebih dari 0 (g per mL) atau dikosongkan")
	}
	if in.StokMin == nil || in.StokMin.Sign() < 0 {
		in.StokMin = rz()
	}
	return nil
}

func densArg(d *big.Rat) any {
	if d == nil {
		return nil
	}
	return Fmt(d, 4)
}

// CreateBahan membuat bahan; harga awal masuk riwayat harga, stok awal masuk buku besar (SALDO_AWAL).
func (s *Service) CreateBahan(in BahanIn, userID int64) (int64, error) {
	um, err := LoadUnits(s.DB)
	if err != nil {
		return 0, err
	}
	if err := in.validate(um); err != nil {
		return 0, err
	}
	if in.HargaKemasan == nil || in.HargaKemasan.Sign() < 0 {
		return 0, UErr("Harga per kemasan wajib diisi")
	}
	if in.StokAwal == nil || in.StokAwal.Sign() < 0 {
		in.StokAwal = rz()
	}
	var id int64
	err = s.tx(func(tx *sql.Tx) error {
		r, err := tx.Exec(`INSERT INTO bahan (kode, nama, kategori, satuan_dasar, satuan_beli, isi_kemasan, densitas, stok_minimum, aktif)
			VALUES (?,?,?,?,?,?,?,?,1)`, in.Kode, in.Nama, in.Kategori, in.SatuanDasar, in.SatuanBeli, Fmt(in.IsiKemasan, 4), densArg(in.Densitas), Fmt(in.StokMin, 4))
		if err != nil {
			return err
		}
		id, _ = r.LastInsertId()
		if _, err := tx.Exec("INSERT INTO bahan_riwayat_harga (bahan_id, tanggal_berlaku, harga_kemasan, sumber, dibuat_oleh) VALUES (?,?,?,'AWAL',?)",
			id, s.Today(), Fmt(in.HargaKemasan, 2), userID); err != nil {
			return err
		}
		avg := Round(div(in.HargaKemasan, in.IsiKemasan), 6)
		if _, err := tx.Exec("UPDATE bahan SET harga_rata = ? WHERE id = ?", Fmt(avg, 6), id); err != nil {
			return err
		}
		if in.StokAwal.Sign() > 0 {
			_, err = catatTransaksi(tx, id, s.Today(), "SALDO_AWAL", in.StokAwal, avg, in.StokAwal, avg, "MANUAL", 0, "Saldo awal", userID)
		}
		return err
	})
	return id, FriendlyDBErr(err)
}

// UpdateBahan mengubah data master (bukan stok dan bukan harga; keduanya lewat transaksi).
func (s *Service) UpdateBahan(id int64, in BahanIn) error {
	um, err := LoadUnits(s.DB)
	if err != nil {
		return err
	}
	if err := in.validate(um); err != nil {
		return err
	}
	return FriendlyDBErr(s.tx(func(tx *sql.Tx) error {
		var oldUnit string
		if err := tx.QueryRow("SELECT satuan_dasar FROM bahan WHERE id = ? FOR UPDATE", id).Scan(&oldUnit); err != nil {
			return UErr("Bahan tidak ditemukan")
		}
		if oldUnit != in.SatuanDasar {
			n, err := countBahanRefs(tx, id, true)
			if err != nil {
				return err
			}
			if n > 0 {
				return UErr("Satuan dasar tidak dapat diubah karena bahan sudah dipakai di resep atau transaksi")
			}
		}
		aktif := 0
		if in.Aktif {
			aktif = 1
		}
		if _, err := tx.Exec(`UPDATE bahan SET kode=?, nama=?, kategori=?, satuan_dasar=?, satuan_beli=?, isi_kemasan=?, densitas=?, stok_minimum=?, aktif=? WHERE id=?`,
			in.Kode, in.Nama, in.Kategori, in.SatuanDasar, in.SatuanBeli, Fmt(in.IsiKemasan, 4), densArg(in.Densitas), Fmt(in.StokMin, 4), aktif, id); err != nil {
			return err
		}
		return s.validateRecipes(tx) // densitas/satuan baru tidak boleh merusak resep yang ada
	}))
}

func countBahanRefs(q Querier, id int64, termasukStok bool) (int, error) {
	var n int
	query := `SELECT (SELECT COUNT(*) FROM komponen_item WHERE bahan_id=?) + (SELECT COUNT(*) FROM pembelian_item WHERE bahan_id=?)
		+ (SELECT COUNT(*) FROM produksi_kebutuhan WHERE bahan_id=?) + (SELECT COUNT(*) FROM produksi_pemakaian WHERE bahan_id=?)
		+ (SELECT COUNT(*) FROM hpp_detail WHERE bahan_id=?)`
	args := []any{id, id, id, id, id}
	if termasukStok {
		query += " + (SELECT COUNT(*) FROM transaksi_stok WHERE bahan_id=?)"
		args = append(args, id)
	}
	err := q.QueryRow(query, args...).Scan(&n)
	return n, err
}

// DeleteBahan: hanya bahan yang belum pernah dipakai. Selain itu gunakan penonaktifan.
func (s *Service) DeleteBahan(id int64) error {
	return FriendlyDBErr(s.tx(func(tx *sql.Tx) error {
		n, err := countBahanRefs(tx, id, true)
		if err != nil {
			return err
		}
		var manual int
		tx.QueryRow("SELECT COUNT(*) FROM bahan_riwayat_harga WHERE bahan_id=? AND sumber <> 'AWAL'", id).Scan(&manual)
		if n > 0 || manual > 0 {
			return UErr("Bahan sudah dipakai pada resep/transaksi/riwayat harga, sehingga tidak boleh dihapus. Nonaktifkan bahan ini sebagai gantinya.")
		}
		if _, err := tx.Exec("DELETE FROM bahan_riwayat_harga WHERE bahan_id=?", id); err != nil {
			return err
		}
		_, err = tx.Exec("DELETE FROM bahan WHERE id=?", id)
		return err
	}))
}

func (s *Service) SetBahanAktif(id int64, aktif bool) error {
	v := 0
	if aktif {
		v = 1
	}
	_, err := s.DB.Exec("UPDATE bahan SET aktif=? WHERE id=?", v, id)
	return err
}

// UbahHarga menambah baris riwayat harga MANUAL. Baris lama tidak diubah.
func (s *Service) UbahHarga(bahanID int64, harga *big.Rat, tanggal string, userID int64) error {
	if harga == nil || harga.Sign() < 0 {
		return UErr("Harga tidak valid")
	}
	if _, err := ParseDate(tanggal); err != nil {
		return UErr("Tanggal berlaku tidak valid")
	}
	return s.tx(func(tx *sql.Tx) error {
		var exists int
		tx.QueryRow("SELECT COUNT(*) FROM bahan WHERE id=?", bahanID).Scan(&exists)
		if exists == 0 {
			return UErr("Bahan tidak ditemukan")
		}
		var last sql.NullString
		tx.QueryRow("SELECT harga_kemasan FROM v_harga_terakhir WHERE bahan_id=?", bahanID).Scan(&last)
		if last.Valid && R(last.String).Cmp(harga) == 0 {
			return UErr("Harga sama dengan harga terakhir; tidak ada perubahan")
		}
		_, err := tx.Exec("INSERT INTO bahan_riwayat_harga (bahan_id, tanggal_berlaku, harga_kemasan, sumber, dibuat_oleh) VALUES (?,?,?,'MANUAL',?)",
			bahanID, tanggal, Fmt(harga, 2), userID)
		return err
	})
}

// validateRecipes memastikan seluruh resep tetap dapat diuraikan (tanpa siklus, satuan konsisten).
func (s *Service) validateRecipes(q Querier) error {
	g, err := LoadGraph(q)
	if err != nil {
		return err
	}
	if _, err := g.TopoOrder(); err != nil {
		return err
	}
	for id := range g.Menu {
		if _, err := g.ExplodeMenus(map[int64]*big.Rat{id: ri(1)}); err != nil {
			return err
		}
	}
	kn := map[int64]*big.Rat{}
	for id, k := range g.Komp {
		kn[id] = mul(k.YieldQty, g.Units[k.SatuanHasil].Faktor)
	}
	_, err = g.ExplodeKomp(kn)
	return err
}

// ---------- Riwayat versi resep ----------

type snapLine struct {
	Bahan  string `json:"bahan,omitempty"`
	Komp   string `json:"komponen,omitempty"`
	Qty    string `json:"qty"`
	Satuan string `json:"satuan"`
}

func (s *Service) snapshotKomp(tx *sql.Tx, id int64, userID int64, catatan string) error {
	if _, err := tx.Exec("UPDATE komponen SET versi = versi + 1 WHERE id = ?", id); err != nil {
		return err
	}
	var versi int
	var kode, yield, sat string
	if err := tx.QueryRow("SELECT versi, kode, yield_qty, satuan_hasil FROM komponen WHERE id=?", id).Scan(&versi, &kode, &yield, &sat); err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT COALESCE(b.kode,''), COALESCE(k.kode,''), i.qty, i.satuan FROM komponen_item i
		LEFT JOIN bahan b ON b.id = i.bahan_id LEFT JOIN komponen k ON k.id = i.sub_komponen_id WHERE i.komponen_id = ? ORDER BY i.id`, id)
	if err != nil {
		return err
	}
	var lines []snapLine
	for rows.Next() {
		var l snapLine
		rows.Scan(&l.Bahan, &l.Komp, &l.Qty, &l.Satuan)
		lines = append(lines, l)
	}
	rows.Close()
	js, _ := json.Marshal(map[string]any{"kode": kode, "yield": yield + " " + sat, "items": lines})
	_, err = tx.Exec("INSERT INTO resep_riwayat (jenis, ref_id, versi, isi, catatan, user_id) VALUES ('KOMPONEN',?,?,?,?,?)", id, versi, string(js), catatan, userID)
	return err
}

func (s *Service) snapshotMenu(tx *sql.Tx, id int64, userID int64, catatan string) error {
	if _, err := tx.Exec("UPDATE menu SET versi = versi + 1 WHERE id = ?", id); err != nil {
		return err
	}
	var versi int
	var kode string
	if err := tx.QueryRow("SELECT versi, kode FROM menu WHERE id=?", id).Scan(&versi, &kode); err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT k.kode, i.qty, i.satuan FROM menu_item i JOIN komponen k ON k.id = i.komponen_id WHERE i.menu_id = ? ORDER BY i.id`, id)
	if err != nil {
		return err
	}
	var lines []snapLine
	for rows.Next() {
		var l snapLine
		rows.Scan(&l.Komp, &l.Qty, &l.Satuan)
		lines = append(lines, l)
	}
	rows.Close()
	js, _ := json.Marshal(map[string]any{"kode": kode, "items": lines})
	_, err = tx.Exec("INSERT INTO resep_riwayat (jenis, ref_id, versi, isi, catatan, user_id) VALUES ('MENU',?,?,?,?,?)", id, versi, string(js), catatan, userID)
	return err
}

// ---------- Komponen ----------

type KomponenIn struct {
	Kode, Nama, SatuanHasil, Catatan string
	YieldQty                         *big.Rat
	Aktif                            bool
}

func (in *KomponenIn) validate(um UnitMap) error {
	in.Kode, in.Nama = strings.TrimSpace(in.Kode), strings.TrimSpace(in.Nama)
	if in.Kode == "" || in.Nama == "" || len(in.Kode) > 20 || len(in.Nama) > 100 || len(in.Catatan) > 255 {
		return UErr("Kode dan nama komponen wajib diisi (kode maks. 20, nama maks. 100 karakter)")
	}
	if _, ok := um[in.SatuanHasil]; !ok {
		return UErr("Satuan hasil tidak dikenal")
	}
	if in.YieldQty == nil || in.YieldQty.Sign() <= 0 {
		return UErr("Basis hasil resep (yield) harus lebih dari 0")
	}
	return nil
}

func (s *Service) SaveKomponen(id int64, in KomponenIn, userID int64) (int64, error) {
	um, err := LoadUnits(s.DB)
	if err != nil {
		return 0, err
	}
	if err := in.validate(um); err != nil {
		return 0, err
	}
	err = s.tx(func(tx *sql.Tx) error {
		aktif := 0
		if in.Aktif || id == 0 {
			aktif = 1
		}
		if id == 0 {
			r, err := tx.Exec("INSERT INTO komponen (kode, nama, satuan_hasil, yield_qty, catatan, aktif) VALUES (?,?,?,?,?,1)",
				in.Kode, in.Nama, in.SatuanHasil, Fmt(in.YieldQty, 4), in.Catatan)
			if err != nil {
				return err
			}
			id, _ = r.LastInsertId()
			_, err = tx.Exec("INSERT INTO resep_riwayat (jenis, ref_id, versi, isi, catatan, user_id) VALUES ('KOMPONEN',?,1,?,'Komponen dibuat',?)",
				id, `{"items":[]}`, userID)
			return err
		}
		var oy, os string
		if err := tx.QueryRow("SELECT yield_qty, satuan_hasil FROM komponen WHERE id=? FOR UPDATE", id).Scan(&oy, &os); err != nil {
			return UErr("Komponen tidak ditemukan")
		}
		if _, err := tx.Exec("UPDATE komponen SET kode=?, nama=?, satuan_hasil=?, yield_qty=?, catatan=?, aktif=? WHERE id=?",
			in.Kode, in.Nama, in.SatuanHasil, Fmt(in.YieldQty, 4), in.Catatan, aktif, id); err != nil {
			return err
		}
		if R(oy).Cmp(in.YieldQty) != 0 || os != in.SatuanHasil {
			if err := s.snapshotKomp(tx, id, userID, "Basis hasil diubah: "+oy+" "+os+" → "+Fmt(in.YieldQty, 4)+" "+in.SatuanHasil); err != nil {
				return err
			}
		}
		return s.validateRecipes(tx)
	})
	return id, FriendlyDBErr(err)
}

type KompItemIn struct {
	KomponenID, BahanID, SubID int64
	Qty                        *big.Rat
	Satuan                     string
}

// SaveKomponenItem menambah/memperbarui satu baris resep komponen. Menolak siklus dan satuan yang
// tidak dapat dikonversi. Setiap perubahan menaikkan versi dan tercatat di riwayat resep.
func (s *Service) SaveKomponenItem(in KompItemIn, userID int64) error {
	if (in.BahanID == 0) == (in.SubID == 0) {
		return UErr("Pilih salah satu: bahan baku ATAU komponen olahan")
	}
	if in.Qty == nil || in.Qty.Sign() <= 0 {
		return UErr("Jumlah harus lebih dari 0")
	}
	return FriendlyDBErr(s.tx(func(tx *sql.Tx) error {
		var exists int
		tx.QueryRow("SELECT COUNT(*) FROM komponen WHERE id=? FOR UPDATE", in.KomponenID).Scan(&exists)
		if exists == 0 {
			return UErr("Komponen tidak ditemukan")
		}
		g, err := LoadGraph(tx)
		if err != nil {
			return err
		}
		if _, ok := g.Units[in.Satuan]; !ok {
			return UErr("Satuan tidak dikenal")
		}
		var bahanArg, subArg any
		if in.SubID != 0 {
			sk := g.Komp[in.SubID]
			if sk == nil {
				return UErr("Sub-komponen tidak ditemukan")
			}
			if g.WouldCreateCycle(in.KomponenID, in.SubID) {
				return UErr("Siklus resep ditolak: %s tidak boleh memakai %s karena %s sudah (langsung atau tidak langsung) memakai %s",
					g.Komp[in.KomponenID].Kode, sk.Kode, sk.Kode, g.Komp[in.KomponenID].Kode)
			}
			if _, err := g.Units.ToBaseDim(in.Qty, in.Satuan, g.Units[sk.SatuanHasil].Dimensi); err != nil {
				return err
			}
			subArg = in.SubID
		} else {
			b := g.Bahan[in.BahanID]
			if b == nil {
				return UErr("Bahan tidak ditemukan")
			}
			if _, err := g.Units.ToUnit(in.Qty, in.Satuan, b.SatuanDasar, b.Densitas); err != nil {
				return err
			}
			bahanArg = in.BahanID
		}
		if _, err := tx.Exec(`INSERT INTO komponen_item (komponen_id, bahan_id, sub_komponen_id, qty, satuan) VALUES (?,?,?,?,?)
			ON DUPLICATE KEY UPDATE qty = VALUES(qty), satuan = VALUES(satuan)`, in.KomponenID, bahanArg, subArg, Fmt(in.Qty, 4), in.Satuan); err != nil {
			return err
		}
		if err := s.snapshotKomp(tx, in.KomponenID, userID, "Baris resep ditambah/diubah"); err != nil {
			return err
		}
		return s.validateRecipes(tx)
	}))
}

func (s *Service) DeleteKomponenItem(itemID, userID int64) error {
	return FriendlyDBErr(s.tx(func(tx *sql.Tx) error {
		var kid int64
		if err := tx.QueryRow("SELECT komponen_id FROM komponen_item WHERE id=? FOR UPDATE", itemID).Scan(&kid); err != nil {
			return UErr("Baris resep tidak ditemukan")
		}
		if _, err := tx.Exec("DELETE FROM komponen_item WHERE id=?", itemID); err != nil {
			return err
		}
		return s.snapshotKomp(tx, kid, userID, "Baris resep dihapus")
	}))
}

// DeleteKomponen: hanya bila tidak dipakai menu/komponen lain dan tidak ada jejak HPP.
func (s *Service) DeleteKomponen(id int64) error {
	return FriendlyDBErr(s.tx(func(tx *sql.Tx) error {
		var n int
		tx.QueryRow(`SELECT (SELECT COUNT(*) FROM menu_item WHERE komponen_id=?) + (SELECT COUNT(*) FROM komponen_item WHERE sub_komponen_id=?)
			+ (SELECT COUNT(*) FROM hpp_detail WHERE komponen_id=?)`, id, id, id).Scan(&n)
		if n > 0 {
			return UErr("Komponen masih dipakai oleh menu/komponen lain atau tercatat di riwayat HPP. Nonaktifkan sebagai gantinya.")
		}
		_, err := tx.Exec("DELETE FROM komponen WHERE id=?", id)
		return err
	}))
}

// ---------- Menu ----------

type MenuIn struct {
	Kode, Nama, Jenis string
	HargaJual         *big.Rat // boleh nil
	Aktif             bool
}

func (s *Service) SaveMenu(id int64, in MenuIn, userID int64) (int64, error) {
	in.Kode, in.Nama = strings.TrimSpace(in.Kode), strings.TrimSpace(in.Nama)
	if in.Kode == "" || in.Nama == "" || len(in.Kode) > 20 || len(in.Nama) > 100 {
		return 0, UErr("Kode dan nama menu wajib diisi (kode maks. 20, nama maks. 100 karakter)")
	}
	if in.Jenis != "NASI_KOTAK" && in.Jenis != "PRASMANAN" {
		return 0, UErr("Jenis layanan tidak valid")
	}
	var hj any
	if in.HargaJual != nil {
		if in.HargaJual.Sign() < 0 {
			return 0, UErr("Harga jual tidak boleh negatif")
		}
		hj = Fmt(in.HargaJual, 2)
	}
	if id == 0 {
		r, err := s.DB.Exec("INSERT INTO menu (kode, nama, jenis_layanan, harga_jual) VALUES (?,?,?,?)", in.Kode, in.Nama, in.Jenis, hj)
		if err != nil {
			return 0, FriendlyDBErr(err)
		}
		id, _ = r.LastInsertId()
		s.DB.Exec("INSERT INTO resep_riwayat (jenis, ref_id, versi, isi, catatan, user_id) VALUES ('MENU',?,1,'{\"items\":[]}','Menu dibuat',?)", id, userID)
		return id, nil
	}
	aktif := 0
	if in.Aktif {
		aktif = 1
	}
	_, err := s.DB.Exec("UPDATE menu SET kode=?, nama=?, jenis_layanan=?, harga_jual=?, aktif=? WHERE id=?", in.Kode, in.Nama, in.Jenis, hj, aktif, id)
	return id, FriendlyDBErr(err)
}

func (s *Service) SaveMenuItem(menuID, kompID int64, qty *big.Rat, satuan string, userID int64) error {
	if qty == nil || qty.Sign() <= 0 {
		return UErr("Jumlah harus lebih dari 0")
	}
	return FriendlyDBErr(s.tx(func(tx *sql.Tx) error {
		var exists int
		tx.QueryRow("SELECT COUNT(*) FROM menu WHERE id=? FOR UPDATE", menuID).Scan(&exists)
		if exists == 0 {
			return UErr("Menu tidak ditemukan")
		}
		g, err := LoadGraph(tx)
		if err != nil {
			return err
		}
		k := g.Komp[kompID]
		if k == nil {
			return UErr("Komponen tidak ditemukan")
		}
		if _, err := g.Units.ToBaseDim(qty, satuan, g.Units[k.SatuanHasil].Dimensi); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO menu_item (menu_id, komponen_id, qty, satuan) VALUES (?,?,?,?)
			ON DUPLICATE KEY UPDATE qty = VALUES(qty), satuan = VALUES(satuan)`, menuID, kompID, Fmt(qty, 4), satuan); err != nil {
			return err
		}
		return s.snapshotMenu(tx, menuID, userID, "Komponen menu ditambah/diubah")
	}))
}

func (s *Service) DeleteMenuItem(itemID, userID int64) error {
	return FriendlyDBErr(s.tx(func(tx *sql.Tx) error {
		var mid int64
		if err := tx.QueryRow("SELECT menu_id FROM menu_item WHERE id=? FOR UPDATE", itemID).Scan(&mid); err != nil {
			return UErr("Baris tidak ditemukan")
		}
		if _, err := tx.Exec("DELETE FROM menu_item WHERE id=?", itemID); err != nil {
			return err
		}
		return s.snapshotMenu(tx, mid, userID, "Komponen menu dihapus")
	}))
}

func (s *Service) DeleteMenu(id int64) error {
	var n int
	s.DB.QueryRow("SELECT (SELECT COUNT(*) FROM pesanan_item WHERE menu_id=?) + (SELECT COUNT(*) FROM hpp_snapshot WHERE menu_id=?)", id, id).Scan(&n)
	if n > 0 {
		return UErr("Menu sudah dipakai pada pesanan atau riwayat HPP, sehingga tidak boleh dihapus. Nonaktifkan sebagai gantinya.")
	}
	_, err := s.DB.Exec("DELETE FROM menu WHERE id=?", id)
	return FriendlyDBErr(err)
}
