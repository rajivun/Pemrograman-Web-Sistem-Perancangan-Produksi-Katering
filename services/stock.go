package services

import (
	"database/sql"
	"fmt"
	"math/big"
	"strings"
)

// lockBahan mengunci baris bahan (SELECT ... FOR UPDATE) dan mengembalikan saldo, harga rata-rata, isi kemasan.
func lockBahan(tx *sql.Tx, id int64) (nama string, saldo, avg, isi *big.Rat, err error) {
	var sa, av, is string
	err = tx.QueryRow("SELECT nama, stok_saldo, harga_rata, isi_kemasan FROM bahan WHERE id = ? FOR UPDATE", id).Scan(&nama, &sa, &av, &is)
	if err == sql.ErrNoRows {
		return "", nil, nil, nil, UErr("Bahan id %d tidak ditemukan", id)
	}
	return nama, R(sa), R(av), R(is), err
}

// catatTransaksi menyisipkan baris buku besar dan memperbarui saldo & harga rata-rata bahan.
// Dipanggil DI DALAM transaksi pemanggil. Menolak saldo negatif.
func catatTransaksi(tx *sql.Tx, bahanID int64, tanggal, jenis string, qty, hargaSatuan, saldoBaru, avgBaru *big.Rat,
	refTipe string, refID int64, alasan string, userID int64) (int64, error) {
	if saldoBaru.Sign() < 0 {
		return 0, UErr("Stok tidak boleh negatif")
	}
	var ref, als any
	if refID > 0 {
		ref = refID
	}
	if alasan != "" {
		als = alasan
	}
	r, err := tx.Exec(`INSERT INTO transaksi_stok (bahan_id, tanggal, jenis, qty, harga_satuan, saldo_setelah, ref_tipe, ref_id, alasan, dibuat_oleh)
		VALUES (?,?,?,?,?,?,?,?,?,?)`, bahanID, tanggal, jenis, Fmt(qty, 4), Fmt(hargaSatuan, 6), Fmt(saldoBaru, 4), refTipe, ref, als, nullUser(userID))
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec("UPDATE bahan SET stok_saldo = ?, harga_rata = ? WHERE id = ?", Fmt(saldoBaru, 4), Fmt(avgBaru, 6), bahanID); err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

type PembelianItemIn struct {
	BahanID int64
	Jml     *big.Rat // jumlah kemasan
	Harga   *big.Rat // harga per kemasan
}

type PembelianIn struct {
	Tanggal, Pemasok, Catatan string
	ProduksiID                int64
	Items                     []PembelianItemIn
}

// CatatPembelian mencatat penerimaan bahan: menambah stok, memperbarui harga rata-rata tertimbang dan
// menambah riwayat harga bila harga kemasan berbeda dari harga terakhir. Satu transaksi database.
func (s *Service) CatatPembelian(in PembelianIn, userID int64) (int64, string, error) {
	if _, err := ParseDate(in.Tanggal); err != nil {
		return 0, "", UErr("Tanggal pembelian tidak valid")
	}
	if len(in.Items) == 0 {
		return 0, "", UErr("Pembelian harus memuat minimal satu bahan")
	}
	seen := map[int64]bool{}
	for _, it := range in.Items {
		if it.Jml == nil || it.Jml.Sign() <= 0 {
			return 0, "", UErr("Jumlah kemasan harus lebih dari 0")
		}
		if it.Harga == nil || it.Harga.Sign() < 0 {
			return 0, "", UErr("Harga per kemasan tidak valid")
		}
		if seen[it.BahanID] {
			return 0, "", UErr("Bahan yang sama muncul lebih dari sekali dalam satu pembelian")
		}
		seen[it.BahanID] = true
	}
	var id int64
	var no string
	err := s.tx(func(tx *sql.Tx) error {
		prefix := "PB-" + strings.ReplaceAll(in.Tanggal, "-", "") + "-"
		var n int
		if err := tx.QueryRow("SELECT COUNT(*) FROM pembelian WHERE no_pembelian LIKE ?", prefix+"%").Scan(&n); err != nil {
			return err
		}
		no = fmt.Sprintf("%s%03d", prefix, n+1)
		var prod, sup, cat any
		if in.ProduksiID > 0 {
			prod = in.ProduksiID
		}
		if in.Pemasok != "" {
			sup = in.Pemasok
		}
		if in.Catatan != "" {
			cat = in.Catatan
		}
		r, err := tx.Exec("INSERT INTO pembelian (no_pembelian, tanggal, pemasok, produksi_id, catatan, dibuat_oleh) VALUES (?,?,?,?,?,?)",
			no, in.Tanggal, sup, prod, cat, userID)
		if err != nil {
			return err
		}
		id, _ = r.LastInsertId()
		for _, it := range in.Items {
			_, saldo, avg, isi, err := lockBahan(tx, it.BahanID)
			if err != nil {
				return err
			}
			qty := mul(it.Jml, isi)         // kemasan -> satuan dasar
			unitPrice := div(it.Harga, isi) // harga per satuan dasar
			saldoBaru := add(saldo, qty)
			avgBaru := div(add(mul(saldo, avg), mul(qty, unitPrice)), saldoBaru) // rata-rata tertimbang bergerak
			if _, err := tx.Exec("INSERT INTO pembelian_item (pembelian_id, bahan_id, jml_kemasan, harga_kemasan) VALUES (?,?,?,?)",
				id, it.BahanID, Fmt(it.Jml, 3), Fmt(it.Harga, 2)); err != nil {
				return err
			}
			if _, err := catatTransaksi(tx, it.BahanID, in.Tanggal, "PEMBELIAN", qty, Round(unitPrice, 6), saldoBaru,
				Round(avgBaru, 6), "PEMBELIAN", id, "", userID); err != nil {
				return err
			}
			var last sql.NullString
			err = tx.QueryRow("SELECT harga_kemasan FROM v_harga_terakhir WHERE bahan_id = ?", it.BahanID).Scan(&last)
			if err != nil && err != sql.ErrNoRows {
				return err
			}
			if !last.Valid || R(last.String).Cmp(it.Harga) != 0 {
				if _, err := tx.Exec(`INSERT INTO bahan_riwayat_harga (bahan_id, tanggal_berlaku, harga_kemasan, sumber, pembelian_id, dibuat_oleh)
					VALUES (?,?,?,'PEMBELIAN',?,?)`, it.BahanID, in.Tanggal, Fmt(it.Harga, 2), id, userID); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return 0, "", err
	}
	s.RecalcAllPending(userID) // daftar belanja mengikuti stok terbaru
	return id, no, nil
}

// CatatPemakaian mencatat pemakaian bahan aktual untuk tanggal produksi dan menandai produksi SELESAI.
//   - Hanya boleh SEKALI per tanggal produksi (RENCANA -> SELESAI), sehingga perhitungan ulang atau klik ganda
//     tidak mengurangi stok dua kali.
//   - Hanya di sini stok fisik berkurang. Kuantitas aktual boleh berbeda dari rencana.
//   - Pemakaian melebihi saldo ditolak.
func (s *Service) CatatPemakaian(tanggal string, aktual map[int64]*big.Rat, userID int64) error {
	err := s.tx(func(tx *sql.Tx) error {
		var pid int64
		var status string
		var dihitung sql.NullString
		err := tx.QueryRow("SELECT id, status, dihitung_pada FROM produksi WHERE tanggal_produksi = ? FOR UPDATE", tanggal).Scan(&pid, &status, &dihitung)
		if err == sql.ErrNoRows || (err == nil && !dihitung.Valid) {
			return UErr("Kebutuhan bahan tanggal %s belum dihitung. Hitung kebutuhan terlebih dahulu.", tanggal)
		}
		if err != nil {
			return err
		}
		if status == "SELESAI" {
			return UErr("Pemakaian bahan tanggal %s sudah dicatat sebelumnya. Koreksi dilakukan lewat penyesuaian stok.", tanggal)
		}
		rows, err := tx.Query("SELECT bahan_id, kebutuhan_kotor FROM produksi_kebutuhan WHERE produksi_id = ? ORDER BY bahan_id", pid)
		if err != nil {
			return err
		}
		type plan struct {
			id  int64
			qty *big.Rat
		}
		var plans []plan
		for rows.Next() {
			var id int64
			var q string
			if err := rows.Scan(&id, &q); err != nil {
				rows.Close()
				return err
			}
			plans = append(plans, plan{id, R(q)})
		}
		rows.Close()
		for _, p := range plans {
			a, ok := aktual[p.id]
			if !ok || a == nil {
				a = p.qty // bila tidak diisi, dianggap sama dengan rencana
			}
			if a.Sign() < 0 {
				return UErr("Pemakaian aktual tidak boleh negatif")
			}
			nama, saldo, avg, _, err := lockBahan(tx, p.id)
			if err != nil {
				return err
			}
			var tsID any
			if a.Sign() > 0 {
				if a.Cmp(saldo) > 0 {
					return UErr("Stok %s tidak cukup: saldo %s, pemakaian %s. Catat pembelian atau penyesuaian stok terlebih dahulu.",
						nama, Fmt(saldo, 2), Fmt(a, 2))
				}
				id, err := catatTransaksi(tx, p.id, tanggal, "PEMAKAIAN", new(big.Rat).Neg(a), avg, sub(saldo, a), avg,
					"PRODUKSI", pid, "Pemakaian produksi "+tanggal, userID)
				if err != nil {
					return err
				}
				tsID = id
			}
			if _, err := tx.Exec("INSERT INTO produksi_pemakaian (produksi_id, bahan_id, qty_rencana, qty_aktual, transaksi_stok_id) VALUES (?,?,?,?,?)",
				pid, p.id, Fmt(p.qty, 4), Fmt(a, 4), tsID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("UPDATE produksi SET status='SELESAI', selesai_pada=NOW(), selesai_oleh=? WHERE id=?", userID, pid); err != nil {
			return err
		}
		pr, err := tx.Query("SELECT id FROM pesanan WHERE tanggal_produksi = ? AND status = 'DIKONFIRMASI'", tanggal)
		if err != nil {
			return err
		}
		var oids []int64
		for pr.Next() {
			var oid int64
			pr.Scan(&oid)
			oids = append(oids, oid)
		}
		pr.Close()
		for _, oid := range oids {
			if _, err := tx.Exec("UPDATE pesanan SET status='DIPRODUKSI' WHERE id=?", oid); err != nil {
				return err
			}
			if _, err := tx.Exec("INSERT INTO pesanan_riwayat (pesanan_id, user_id, aksi, nilai_lama, nilai_baru, alasan) VALUES (?,?,'STATUS','DIKONFIRMASI','DIPRODUKSI','Produksi selesai, pemakaian dicatat')", oid, userID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.RecalcAllPending(userID) // reservasi tanggal ini dilepas; rencana berikutnya dihitung ulang
	return nil
}

// PenyesuaianStok menetapkan saldo fisik baru (hasil stok opname) dengan alasan wajib.
func (s *Service) PenyesuaianStok(bahanID int64, saldoBaru *big.Rat, tanggal, alasan string, userID int64) error {
	alasan = strings.TrimSpace(alasan)
	if alasan == "" {
		return UErr("Alasan penyesuaian wajib diisi")
	}
	if saldoBaru == nil || saldoBaru.Sign() < 0 {
		return UErr("Saldo baru tidak boleh negatif")
	}
	if _, err := ParseDate(tanggal); err != nil {
		return UErr("Tanggal tidak valid")
	}
	err := s.tx(func(tx *sql.Tx) error {
		_, saldo, avg, _, err := lockBahan(tx, bahanID)
		if err != nil {
			return err
		}
		delta := sub(saldoBaru, saldo)
		if delta.Sign() == 0 {
			return UErr("Saldo baru sama dengan saldo sekarang; tidak ada yang disesuaikan")
		}
		_, err = catatTransaksi(tx, bahanID, tanggal, "PENYESUAIAN", delta, avg, saldoBaru, avg, "MANUAL", 0, alasan, userID)
		return err
	})
	if err != nil {
		return err
	}
	s.RecalcAllPending(userID)
	return nil
}

type StokRow struct {
	ID                                            int64
	Kode, Nama, Kategori, SatuanDasar, SatuanBeli string
	Saldo, Minimum, HargaRata, Nilai, IsiKemasan  string
	Reservasi                                     string
	Rendah                                        bool
}

// ListStok: saldo terkini + nilai persediaan (saldo x harga rata-rata tertimbang) + total reservasi aktif.
func (s *Service) ListStok() ([]StokRow, string, error) {
	rows, err := s.DB.Query(`SELECT b.id, b.kode, b.nama, b.kategori, b.satuan_dasar, b.satuan_beli, b.isi_kemasan, b.stok_saldo, b.stok_minimum, b.harga_rata,
		COALESCE((SELECT SUM(k.qty_reservasi) FROM produksi_kebutuhan k JOIN produksi p ON p.id = k.produksi_id
		          WHERE k.bahan_id = b.id AND p.status = 'RENCANA'),0)
		FROM bahan b WHERE b.aktif = 1 ORDER BY b.kode`)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var out []StokRow
	total := rz()
	for rows.Next() {
		var r StokRow
		if err := rows.Scan(&r.ID, &r.Kode, &r.Nama, &r.Kategori, &r.SatuanDasar, &r.SatuanBeli, &r.IsiKemasan, &r.Saldo, &r.Minimum, &r.HargaRata, &r.Reservasi); err != nil {
			return nil, "", err
		}
		nilai := mul(R(r.Saldo), R(r.HargaRata))
		total = add(total, nilai)
		r.Nilai = Fmt(nilai, 2)
		r.Rendah = R(r.Saldo).Cmp(R(r.Minimum)) < 0
		out = append(out, r)
	}
	return out, Fmt(total, 2), rows.Err()
}

type TransaksiRow struct {
	ID                                                                           int64
	Tanggal, Jenis, Qty, HargaSatuan, SaldoSetelah, RefTipe, Alasan, Waktu, User string
	RefID                                                                        int64
	BahanKode, BahanNama, SatuanDasar                                            string
}

// RiwayatStok: buku besar transaksi, opsional difilter bahan dan rentang tanggal.
func (s *Service) RiwayatStok(bahanID int64, dari, sampai string, limit int) ([]TransaksiRow, error) {
	q := `SELECT t.id, DATE_FORMAT(t.tanggal,'%Y-%m-%d'), t.jenis, t.qty, t.harga_satuan, t.saldo_setelah, t.ref_tipe, COALESCE(t.ref_id,0), COALESCE(t.alasan,''),
		DATE_FORMAT(t.dibuat_pada,'%Y-%m-%d %H:%i'), COALESCE(u.nama,''), b.kode, b.nama, b.satuan_dasar
		FROM transaksi_stok t JOIN bahan b ON b.id = t.bahan_id LEFT JOIN users u ON u.id = t.dibuat_oleh WHERE 1=1`
	var args []any
	if bahanID > 0 {
		q += " AND t.bahan_id = ?"
		args = append(args, bahanID)
	}
	if dari != "" {
		q += " AND t.tanggal >= ?"
		args = append(args, dari)
	}
	if sampai != "" {
		q += " AND t.tanggal <= ?"
		args = append(args, sampai)
	}
	q += " ORDER BY t.tanggal DESC, t.id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TransaksiRow
	for rows.Next() {
		var r TransaksiRow
		if err := rows.Scan(&r.ID, &r.Tanggal, &r.Jenis, &r.Qty, &r.HargaSatuan, &r.SaldoSetelah, &r.RefTipe, &r.RefID, &r.Alasan, &r.Waktu, &r.User,
			&r.BahanKode, &r.BahanNama, &r.SatuanDasar); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CekKonsistensiStok membandingkan bahan.stok_saldo dengan SUM(transaksi_stok.qty).
func (s *Service) CekKonsistensiStok() ([]string, error) {
	rows, err := s.DB.Query(`SELECT b.kode, b.stok_saldo, COALESCE(SUM(t.qty),0) FROM bahan b
		LEFT JOIN transaksi_stok t ON t.bahan_id = b.id GROUP BY b.id, b.kode, b.stok_saldo
		HAVING b.stok_saldo <> COALESCE(SUM(t.qty),0)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var k, a, b string
		rows.Scan(&k, &a, &b)
		out = append(out, fmt.Sprintf("%s: saldo %s != buku besar %s", k, a, b))
	}
	return out, rows.Err()
}

type PembelianRow struct {
	ID                                  int64
	No, Tanggal, Pemasok, Catatan, User string
	JumlahItem                          int64
	Total                               string
}

func (s *Service) ListPembelian(dari, sampai string) ([]PembelianRow, error) {
	q := `SELECT p.id, p.no_pembelian, DATE_FORMAT(p.tanggal,'%Y-%m-%d'), COALESCE(p.pemasok,''), COALESCE(p.catatan,''), u.nama,
		COUNT(i.id), COALESCE(SUM(i.jml_kemasan * i.harga_kemasan),0)
		FROM pembelian p JOIN users u ON u.id = p.dibuat_oleh LEFT JOIN pembelian_item i ON i.pembelian_id = p.id WHERE 1=1`
	var args []any
	if dari != "" {
		q += " AND p.tanggal >= ?"
		args = append(args, dari)
	}
	if sampai != "" {
		q += " AND p.tanggal <= ?"
		args = append(args, sampai)
	}
	q += " GROUP BY p.id, p.no_pembelian, p.tanggal, p.pemasok, p.catatan, u.nama ORDER BY p.tanggal DESC, p.id DESC"
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PembelianRow
	for rows.Next() {
		var r PembelianRow
		if err := rows.Scan(&r.ID, &r.No, &r.Tanggal, &r.Pemasok, &r.Catatan, &r.User, &r.JumlahItem, &r.Total); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type PembelianItemRow struct {
	Kode, Nama, SatuanBeli, SatuanDasar string
	Jml, Harga, Subtotal, QtyDasar      string
}

func (s *Service) GetPembelian(id int64) (*PembelianRow, []PembelianItemRow, error) {
	var p PembelianRow
	err := s.DB.QueryRow(`SELECT p.id, p.no_pembelian, DATE_FORMAT(p.tanggal,'%Y-%m-%d'), COALESCE(p.pemasok,''), COALESCE(p.catatan,''), u.nama
		FROM pembelian p JOIN users u ON u.id = p.dibuat_oleh WHERE p.id = ?`, id).Scan(&p.ID, &p.No, &p.Tanggal, &p.Pemasok, &p.Catatan, &p.User)
	if err == sql.ErrNoRows {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	rows, err := s.DB.Query(`SELECT b.kode, b.nama, b.satuan_beli, b.satuan_dasar, i.jml_kemasan, i.harga_kemasan, i.jml_kemasan * i.harga_kemasan, i.jml_kemasan * b.isi_kemasan
		FROM pembelian_item i JOIN bahan b ON b.id = i.bahan_id WHERE i.pembelian_id = ? ORDER BY b.kode`, id)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var items []PembelianItemRow
	total := rz()
	for rows.Next() {
		var it PembelianItemRow
		if err := rows.Scan(&it.Kode, &it.Nama, &it.SatuanBeli, &it.SatuanDasar, &it.Jml, &it.Harga, &it.Subtotal, &it.QtyDasar); err != nil {
			return nil, nil, err
		}
		total = add(total, R(it.Subtotal))
		items = append(items, it)
	}
	p.Total = Fmt(total, 2)
	return &p, items, rows.Err()
}
