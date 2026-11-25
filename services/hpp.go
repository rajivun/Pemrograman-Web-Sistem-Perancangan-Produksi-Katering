package services

import (
	"database/sql"
	"math/big"
	"sort"
)

type HPPRow struct {
	Kode, Nama, Qty, Satuan, HargaSatuan, Biaya string
}

// HPPResult = HPP BAHAN BAKU per porsi (belum termasuk tenaga kerja, gas, overhead).
type HPPResult struct {
	MenuID                 int64
	Kode, Nama, Dasar      string
	Versi                  int
	PerPorsi               string
	HargaJual              string
	Selisih, SelisihPersen string
	Komponen, Bahan        []HPPRow
	RincianVersi           string
}

// HitungHPP menghitung HPP per porsi suatu menu secara transparan: biaya per komponen (resep bertingkat
// diuraikan sampai bahan baku) dan biaya per bahan. Kedua sudut pandang menghasilkan total yang sama.
func (s *Service) HitungHPP(menuID int64, mode string) (*HPPResult, error) {
	if mode != HargaTerakhir {
		mode = HargaRataRata
	}
	g, err := LoadGraph(s.DB)
	if err != nil {
		return nil, err
	}
	m := g.Menu[menuID]
	if m == nil {
		return nil, UErr("Menu tidak ditemukan")
	}
	if len(m.Items) == 0 {
		return nil, UErr("Menu %s belum memiliki komponen resep", m.Nama)
	}
	res := &HPPResult{MenuID: m.ID, Kode: m.Kode, Nama: m.Nama, Versi: m.Versi, Dasar: mode}
	var hj sql.NullString
	s.DB.QueryRow("SELECT harga_jual FROM menu WHERE id=?", menuID).Scan(&hj)
	res.HargaJual = hj.String

	kompNeed, err := g.MenuToKompNeed(map[int64]*big.Rat{menuID: ri(1)})
	if err != nil {
		return nil, err
	}
	for _, ml := range m.Items {
		k := g.Komp[ml.KompID]
		qb, err := g.Units.ToBaseDim(ml.Qty, ml.Unit, g.Units[k.SatuanHasil].Dimensi)
		if err != nil {
			return nil, err
		}
		bahan, err := g.ExplodeKomp(map[int64]*big.Rat{k.ID: qb})
		if err != nil {
			return nil, err
		}
		res.Komponen = append(res.Komponen, HPPRow{Kode: k.Kode, Nama: k.Nama, Qty: Fmt(ml.Qty, 4), Satuan: ml.Unit, Biaya: Fmt(g.CostOf(bahan, mode), 6)})
	}
	bahan, err := g.ExplodeKomp(kompNeed)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(bahan))
	for id := range bahan {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return g.Bahan[ids[i]].Kode < g.Bahan[ids[j]].Kode })
	total := rz()
	for _, id := range ids {
		b := g.Bahan[id]
		pr := b.PriceUnit(mode)
		c := mul(bahan[id], pr)
		total = add(total, c)
		res.Bahan = append(res.Bahan, HPPRow{Kode: b.Kode, Nama: b.Nama, Qty: Fmt(bahan[id], 6), Satuan: b.SatuanDasar, HargaSatuan: Fmt(pr, 6), Biaya: Fmt(c, 6)})
	}
	res.PerPorsi = Fmt(total, 4)
	res.RincianVersi = g.VersionJSON([]int64{menuID}, kompNeed)
	if res.HargaJual != "" && R(res.HargaJual).Sign() > 0 {
		sel := sub(R(res.HargaJual), total)
		res.Selisih = Fmt(sel, 2)
		res.SelisihPersen = Fmt(mul(div(sel, R(res.HargaJual)), ri(100)), 1)
	}
	return res, nil
}

// SimpanHPP menyimpan snapshot HPP (tidak pernah diubah sesudahnya), lengkap dengan harga dan versi resep.
func (s *Service) SimpanHPP(menuID int64, mode string, userID int64) (int64, error) {
	h, err := s.HitungHPP(menuID, mode)
	if err != nil {
		return 0, err
	}
	var id int64
	err = s.tx(func(tx *sql.Tx) error {
		r, err := tx.Exec(`INSERT INTO hpp_snapshot (menu_id, dasar_harga, cakupan, hpp_per_porsi, versi_menu, rincian_versi, dibuat_oleh)
			VALUES (?,?,'BAHAN_BAKU',?,?,?,?)`, menuID, h.Dasar, h.PerPorsi, h.Versi, h.RincianVersi, userID)
		if err != nil {
			return err
		}
		id, _ = r.LastInsertId()
		for _, k := range h.Komponen {
			if _, err := tx.Exec(`INSERT INTO hpp_detail (snapshot_id, jenis, komponen_id, qty_per_porsi, satuan, biaya_per_porsi)
				VALUES (?,'KOMPONEN',(SELECT id FROM komponen WHERE kode=?),?,?,?)`, id, k.Kode, k.Qty, k.Satuan, k.Biaya); err != nil {
				return err
			}
		}
		for _, b := range h.Bahan {
			if _, err := tx.Exec(`INSERT INTO hpp_detail (snapshot_id, jenis, bahan_id, qty_per_porsi, satuan, harga_satuan, biaya_per_porsi)
				VALUES (?,'BAHAN',(SELECT id FROM bahan WHERE kode=?),?,?,?,?)`, id, b.Kode, b.Qty, b.Satuan, b.HargaSatuan, b.Biaya); err != nil {
				return err
			}
		}
		return nil
	})
	return id, err
}

type SnapshotRow struct {
	ID                                    int64
	MenuID                                int64
	MenuKode, MenuNama, Waktu, Dasar, HPP string
	Versi                                 int
	User                                  string
}

func (s *Service) ListSnapshotHPP(menuID int64, limit int) ([]SnapshotRow, error) {
	q := `SELECT h.id, h.menu_id, m.kode, m.nama, DATE_FORMAT(h.dihitung_pada,'%Y-%m-%d %H:%i'), h.dasar_harga, h.hpp_per_porsi, h.versi_menu, COALESCE(u.nama,'')
		FROM hpp_snapshot h JOIN menu m ON m.id = h.menu_id LEFT JOIN users u ON u.id = h.dibuat_oleh WHERE 1=1`
	var args []any
	if menuID > 0 {
		q += " AND h.menu_id = ?"
		args = append(args, menuID)
	}
	q += " ORDER BY h.dihitung_pada DESC, h.id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SnapshotRow
	for rows.Next() {
		var r SnapshotRow
		if err := rows.Scan(&r.ID, &r.MenuID, &r.MenuKode, &r.MenuNama, &r.Waktu, &r.Dasar, &r.HPP, &r.Versi, &r.User); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type SnapshotDetail struct {
	SnapshotRow
	Cakupan, RincianVersi string
	Komponen, Bahan       []HPPRow
}

// GetSnapshotHPP membaca snapshot persis seperti saat disimpan (tidak dihitung ulang).
func (s *Service) GetSnapshotHPP(id int64) (*SnapshotDetail, error) {
	d := &SnapshotDetail{}
	var rv sql.NullString
	err := s.DB.QueryRow(`SELECT h.id, h.menu_id, m.kode, m.nama, DATE_FORMAT(h.dihitung_pada,'%Y-%m-%d %H:%i'), h.dasar_harga, h.hpp_per_porsi, h.versi_menu, COALESCE(u.nama,''), h.cakupan, h.rincian_versi
		FROM hpp_snapshot h JOIN menu m ON m.id = h.menu_id LEFT JOIN users u ON u.id = h.dibuat_oleh WHERE h.id = ?`, id).
		Scan(&d.ID, &d.MenuID, &d.MenuKode, &d.MenuNama, &d.Waktu, &d.Dasar, &d.HPP, &d.Versi, &d.User, &d.Cakupan, &rv)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d.RincianVersi = rv.String
	rows, err := s.DB.Query(`SELECT d.jenis, COALESCE(k.kode, b.kode, ''), COALESCE(k.nama, b.nama, ''), d.qty_per_porsi, d.satuan, COALESCE(d.harga_satuan,''), d.biaya_per_porsi
		FROM hpp_detail d LEFT JOIN komponen k ON k.id = d.komponen_id LEFT JOIN bahan b ON b.id = d.bahan_id WHERE d.snapshot_id = ? ORDER BY d.id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var jenis string
		var r HPPRow
		if err := rows.Scan(&jenis, &r.Kode, &r.Nama, &r.Qty, &r.Satuan, &r.HargaSatuan, &r.Biaya); err != nil {
			return nil, err
		}
		if jenis == "KOMPONEN" {
			d.Komponen = append(d.Komponen, r)
		} else {
			d.Bahan = append(d.Bahan, r)
		}
	}
	return d, rows.Err()
}
