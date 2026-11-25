package services

import (
	"database/sql"
	"log"
	"math/big"
	"sort"
)

// KebutuhanRow = satu baris kebutuhan / daftar belanja (semua jumlah dalam satuan dasar bahan).
type KebutuhanRow struct {
	BahanID                                             int64
	Kode, Nama, SatuanDasar, SatuanBeli                 string
	IsiKemasan, Kotor, StokFisik, DicadangkanLain       string
	Tersedia, Reservasi, Bersih, HargaKemasan, BiayaEst string
	JmlKemasan                                          int64
}

type ProduksiInfo struct {
	ID                                    int64
	Tanggal, Status                       string
	DihitungPada, VersiResep, SelesaiPada string
}

type MenuPorsi struct {
	MenuID     int64
	Kode, Nama string
	Porsi      int64
}

type HasilHitung struct {
	ProduksiID  int64
	Tanggal     string
	JumlahBahan int
	TotalBiaya  string
}

// HitungRencana menghitung kebutuhan bahan satu tanggal produksi:
//  1. ambil pesanan DIKONFIRMASI pada tanggal itu, jumlahkan porsi per menu;
//  2. uraikan menu -> komponen -> bahan baku (kebutuhan kotor);
//  3. stok tersedia = stok fisik - reservasi tanggal produksi LEBIH AWAL yang belum selesai;
//  4. bersih = MAKS(0, kotor - tersedia); kemasan = PEMBULATAN KE ATAS(bersih / isi kemasan);
//  5. hasil MENGGANTI baris lama (idempoten). Stok fisik TIDAK disentuh.
//
// createIfMissing=false: bila belum ada rencana untuk tanggal itu, tidak melakukan apa-apa.
func (s *Service) HitungRencana(tanggal string, userID int64, createIfMissing bool) (*HasilHitung, error) {
	if _, err := ParseDate(tanggal); err != nil {
		return nil, UErr("Tanggal produksi tidak valid (gunakan format YYYY-MM-DD)")
	}
	var res *HasilHitung
	err := s.tx(func(tx *sql.Tx) error {
		var pid int64
		var status string
		err := tx.QueryRow("SELECT id, status FROM produksi WHERE tanggal_produksi = ? FOR UPDATE", tanggal).Scan(&pid, &status)
		switch {
		case err == sql.ErrNoRows:
			if !createIfMissing {
				return errSkip
			}
			r, err := tx.Exec("INSERT INTO produksi (tanggal_produksi) VALUES (?)", tanggal)
			if err != nil {
				return err
			}
			pid, _ = r.LastInsertId()
		case err != nil:
			return err
		case status == "SELESAI":
			return UErr("Produksi tanggal %s sudah selesai dan pemakaian bahan sudah dicatat; tidak dapat dihitung ulang", tanggal)
		}

		rows, err := tx.Query(`SELECT pi.menu_id, SUM(pi.porsi) FROM pesanan p
			JOIN pesanan_item pi ON pi.pesanan_id = p.id
			WHERE p.tanggal_produksi = ? AND p.status = 'DIKONFIRMASI' GROUP BY pi.menu_id ORDER BY pi.menu_id`, tanggal)
		if err != nil {
			return err
		}
		menuPorsi := map[int64]*big.Rat{}
		var menuIDs []int64
		for rows.Next() {
			var mid, porsi int64
			if err := rows.Scan(&mid, &porsi); err != nil {
				rows.Close()
				return err
			}
			menuPorsi[mid] = ri(porsi)
			menuIDs = append(menuIDs, mid)
		}
		rows.Close()

		g, err := LoadGraph(tx)
		if err != nil {
			return err
		}
		kompNeed, err := g.MenuToKompNeed(menuPorsi)
		if err != nil {
			return err
		}
		kotor, err := g.ExplodeKomp(kompNeed)
		if err != nil {
			return err
		}

		lain := map[int64]*big.Rat{}
		rows, err = tx.Query(`SELECT k.bahan_id, SUM(k.qty_reservasi) FROM produksi_kebutuhan k
			JOIN produksi p ON p.id = k.produksi_id
			WHERE p.tanggal_produksi < ? AND p.status <> 'SELESAI' GROUP BY k.bahan_id`, tanggal)
		if err != nil {
			return err
		}
		for rows.Next() {
			var bid int64
			var q string
			if err := rows.Scan(&bid, &q); err != nil {
				rows.Close()
				return err
			}
			lain[bid] = R(q)
		}
		rows.Close()

		if _, err := tx.Exec("DELETE FROM produksi_kebutuhan WHERE produksi_id = ?", pid); err != nil {
			return err
		}
		ids := make([]int64, 0, len(kotor))
		for id := range kotor {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return g.Bahan[ids[i]].Kode < g.Bahan[ids[j]].Kode })
		total := rz()
		for _, id := range ids {
			b := g.Bahan[id]
			k := Round(kotor[id], 4)
			if k.Sign() == 0 {
				continue
			}
			lainQ := orZero(lain[id])
			tersedia := maxR(rz(), sub(b.Stok, lainQ))
			reservasi := minR(k, tersedia)
			bersih := maxR(rz(), sub(k, tersedia)) // tidak pernah negatif
			kemasan := CeilInt(div(bersih, b.IsiKemasan))
			biaya := mul(ri(kemasan), b.HargaKemasan)
			total = add(total, biaya)
			if _, err := tx.Exec(`INSERT INTO produksi_kebutuhan (produksi_id, bahan_id, kebutuhan_kotor, stok_fisik,
				stok_dicadangkan_lain, stok_tersedia, qty_reservasi, kebutuhan_bersih, jml_kemasan, harga_kemasan, biaya_est)
				VALUES (?,?,?,?,?,?,?,?,?,?,?)`, pid, id, Fmt(k, 4), Fmt(b.Stok, 4), Fmt(lainQ, 4), Fmt(tersedia, 4),
				Fmt(reservasi, 4), Fmt(bersih, 4), kemasan, Fmt(b.HargaKemasan, 2), Fmt(biaya, 2)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("UPDATE produksi SET dihitung_pada = NOW(), dihitung_oleh = ?, versi_resep = ? WHERE id = ?",
			nullUser(userID), g.VersionJSON(menuIDs, kompNeed), pid); err != nil {
			return err
		}
		res = &HasilHitung{ProduksiID: pid, Tanggal: tanggal, JumlahBahan: len(ids), TotalBiaya: Fmt(total, 2)}
		return nil
	})
	if err == errSkip {
		return nil, nil
	}
	return res, err
}

func nullUser(id int64) any {
	if id <= 0 {
		return nil
	}
	return id
}

// HitungCascade menghitung ulang tanggal D lalu semua rencana setelahnya yang belum selesai,
// karena reservasi D memengaruhi stok tersedia tanggal-tanggal berikutnya.
func (s *Service) HitungCascade(tanggal string, userID int64, createIfMissing bool) (*HasilHitung, error) {
	res, err := s.HitungRencana(tanggal, userID, createIfMissing)
	if err != nil {
		return nil, err
	}
	return res, s.recalcFrom(tanggal, userID, false)
}

func (s *Service) recalcFrom(tanggal string, userID int64, inclusive bool) error {
	op := ">"
	if inclusive {
		op = ">="
	}
	rows, err := s.DB.Query("SELECT DATE_FORMAT(tanggal_produksi,'%Y-%m-%d') FROM produksi WHERE status='RENCANA' AND dihitung_pada IS NOT NULL AND tanggal_produksi "+op+" ? ORDER BY tanggal_produksi", tanggal)
	if err != nil {
		return err
	}
	var dates []string
	for rows.Next() {
		var d string
		rows.Scan(&d)
		dates = append(dates, d)
	}
	rows.Close()
	for _, d := range dates {
		if _, err := s.HitungRencana(d, userID, false); err != nil {
			return err
		}
	}
	return nil
}

// RecalcAllPending dipanggil setelah stok berubah agar daftar belanja selalu mutakhir.
// Kegagalan dicatat di log dan tidak menggagalkan transaksi utama yang sudah commit.
func (s *Service) RecalcAllPending(userID int64) {
	if err := s.recalcFrom("0000-01-01", userID, true); err != nil {
		log.Printf("peringatan: hitung ulang rencana gagal: %v", err)
	}
}

func (s *Service) GetProduksi(tanggal string) (*ProduksiInfo, error) {
	p := &ProduksiInfo{}
	var dh, vr, sp sql.NullString
	err := s.DB.QueryRow(`SELECT id, DATE_FORMAT(tanggal_produksi,'%Y-%m-%d'), status, dihitung_pada, versi_resep, selesai_pada
		FROM produksi WHERE tanggal_produksi = ?`, tanggal).Scan(&p.ID, &p.Tanggal, &p.Status, &dh, &vr, &sp)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	p.DihitungPada, p.VersiResep, p.SelesaiPada = dh.String, vr.String, sp.String
	return p, err
}

func (s *Service) KebutuhanRows(produksiID int64, hanyaBelanja bool) ([]KebutuhanRow, error) {
	q := `SELECT b.id, b.kode, b.nama, b.satuan_dasar, b.satuan_beli, b.isi_kemasan, k.kebutuhan_kotor, k.stok_fisik,
		k.stok_dicadangkan_lain, k.stok_tersedia, k.qty_reservasi, k.kebutuhan_bersih, k.harga_kemasan, k.biaya_est, k.jml_kemasan
		FROM produksi_kebutuhan k JOIN bahan b ON b.id = k.bahan_id WHERE k.produksi_id = ?`
	if hanyaBelanja {
		q += " AND k.jml_kemasan > 0"
	}
	rows, err := s.DB.Query(q+" ORDER BY b.kode", produksiID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []KebutuhanRow
	for rows.Next() {
		var r KebutuhanRow
		if err := rows.Scan(&r.BahanID, &r.Kode, &r.Nama, &r.SatuanDasar, &r.SatuanBeli, &r.IsiKemasan, &r.Kotor, &r.StokFisik,
			&r.DicadangkanLain, &r.Tersedia, &r.Reservasi, &r.Bersih, &r.HargaKemasan, &r.BiayaEst, &r.JmlKemasan); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func TotalBiayaEstimasi(rows []KebutuhanRow) string {
	t := rz()
	for _, r := range rows {
		t = add(t, R(r.BiayaEst))
	}
	return Fmt(t, 2)
}

// MenuPorsiTanggal = ringkasan menu & porsi dari pesanan valid pada tanggal produksi.
func (s *Service) MenuPorsiTanggal(tanggal string) ([]MenuPorsi, error) {
	rows, err := s.DB.Query(`SELECT m.id, m.kode, m.nama, SUM(pi.porsi) FROM pesanan p
		JOIN pesanan_item pi ON pi.pesanan_id = p.id JOIN menu m ON m.id = pi.menu_id
		WHERE p.tanggal_produksi = ? AND p.status = 'DIKONFIRMASI' GROUP BY m.id, m.kode, m.nama ORDER BY m.kode`, tanggal)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MenuPorsi
	for rows.Next() {
		var m MenuPorsi
		if err := rows.Scan(&m.MenuID, &m.Kode, &m.Nama, &m.Porsi); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

type ProduksiRingkas struct {
	ID                            int64
	Tanggal, Status, DihitungPada string
	JumlahPesanan, TotalPorsi     int64
	JumlahBahan                   int64
}

// ListProduksi: semua tanggal produksi yang punya rencana atau pesanan aktif, terbaru dahulu.
func (s *Service) ListProduksi() ([]ProduksiRingkas, error) {
	rows, err := s.DB.Query(`SELECT DATE_FORMAT(d.tgl,'%Y-%m-%d'), COALESCE(p.id,0), COALESCE(p.status,'BELUM_DIHITUNG'),
		COALESCE(DATE_FORMAT(p.dihitung_pada,'%Y-%m-%d %H:%i'),''),
		(SELECT COUNT(*) FROM pesanan x WHERE x.tanggal_produksi = d.tgl AND x.status IN ('DIKONFIRMASI','DIPRODUKSI')),
		(SELECT COALESCE(SUM(pi.porsi),0) FROM pesanan x JOIN pesanan_item pi ON pi.pesanan_id = x.id
		   WHERE x.tanggal_produksi = d.tgl AND x.status IN ('DIKONFIRMASI','DIPRODUKSI')),
		(SELECT COUNT(*) FROM produksi_kebutuhan k WHERE k.produksi_id = p.id)
		FROM (SELECT tanggal_produksi AS tgl FROM produksi UNION
		      SELECT tanggal_produksi FROM pesanan WHERE status IN ('DIKONFIRMASI','DIPRODUKSI')) d
		LEFT JOIN produksi p ON p.tanggal_produksi = d.tgl ORDER BY d.tgl DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProduksiRingkas
	for rows.Next() {
		var r ProduksiRingkas
		if err := rows.Scan(&r.Tanggal, &r.ID, &r.Status, &r.DihitungPada, &r.JumlahPesanan, &r.TotalPorsi, &r.JumlahBahan); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
