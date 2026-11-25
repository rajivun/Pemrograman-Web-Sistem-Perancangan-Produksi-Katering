package services

import (
	"database/sql"
	"math/big"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

// Pengujian terhadap database sungguhan (MySQL/MariaDB). Database uji "katering_test" dibuat ulang
// dari sql/001..003 pada setiap menjalankan `go test`. Variabel lingkungan:
//   TEST_MYSQL_CLI  perintah klien (default "mariadb -uroot"), dipakai untuk membuat database uji
//   TEST_DB_USER / TEST_DB_PASS  akun yang dipakai tes (default dapur / dapur_pw_test)
// Bila database tidak tersedia, tes dilewati.

var svc *Service

func TestMain(m *testing.M) {
	cli := strings.Fields(getenv("TEST_MYSQL_CLI", "mariadb -uroot"))
	var sqlAll strings.Builder
	for _, f := range []string{"../sql/001_auth_admin.sql", "../sql/002_katering.sql"} {
		b, err := os.ReadFile(f)
		if err != nil {
			panic(err)
		}
		sqlAll.WriteString(strings.ReplaceAll(string(b), "katering_dapur_ibu", "katering_test"))
	}
	sqlAll.WriteString("\nINSERT INTO users (username,email,password,nama,role) VALUES ('admin','admin@test.id','x','Admin Uji','admin');\n")
	b, _ := os.ReadFile("../sql/003_data_contoh.sql")
	sqlAll.WriteString(strings.ReplaceAll(string(b), "katering_dapur_ibu", "katering_test"))
	pre := "DROP DATABASE IF EXISTS katering_test;\n"
	user, pass := getenv("TEST_DB_USER", "dapur"), getenv("TEST_DB_PASS", "dapur_pw_test")
	cmd := exec.Command(cli[0], cli[1:]...)
	cmd.Stdin = strings.NewReader(pre + sqlAll.String() +
		"GRANT SELECT,INSERT,UPDATE,DELETE ON katering_test.* TO '" + user + "'@'127.0.0.1';\nGRANT SELECT,INSERT,UPDATE,DELETE ON katering_test.* TO '" + user + "'@'localhost';\nFLUSH PRIVILEGES;\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		println("SKIP: tidak dapat menyiapkan database uji:", err.Error(), string(out))
		os.Exit(0)
	}
	cfg := mysql.NewConfig()
	cfg.User, cfg.Passwd, cfg.Net, cfg.Addr, cfg.DBName = user, pass, "tcp", "127.0.0.1:3306", "katering_test"
	cfg.ParseTime, cfg.Loc = true, time.UTC
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil || db.Ping() != nil {
		println("SKIP: tidak dapat terhubung ke katering_test")
		os.Exit(0)
	}
	svc = New(db, time.FixedZone("WIB", 7*3600))
	os.Exit(m.Run())
}

func getenv(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

// ---------- pembantu ----------
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("tidak diharapkan galat: %v", err)
	}
}
func idOf(t *testing.T, table, kode string) int64 {
	t.Helper()
	var id int64
	must(t, svc.DB.QueryRow("SELECT id FROM "+table+" WHERE kode=?", kode).Scan(&id))
	return id
}
func plusDays(n int) string {
	d, _ := ParseDate(svc.Today())
	return d.AddDate(0, 0, n).Format("2006-01-02")
}
func cleanPlans(t *testing.T) {
	t.Helper()
	svc.DB.Exec("DELETE FROM produksi_kebutuhan")
	svc.DB.Exec("DELETE FROM produksi WHERE status='RENCANA'")
}
func newOrder(t *testing.T, acara string, items map[string]int64) int64 {
	t.Helper()
	var pel int64
	must(t, svc.DB.QueryRow("SELECT id FROM pelanggan LIMIT 1").Scan(&pel))
	in := OrderIn{PelangganID: pel, TglPesan: svc.Today(), TglAcara: acara, TglProduksi: acara, Jenis: "NASI_KOTAK"}
	for kode, p := range items {
		in.Items = append(in.Items, OrderItemIn{MenuID: idOf(t, "menu", kode), Porsi: p})
	}
	id, _, err := svc.CreatePesanan(in, 1)
	must(t, err)
	return id
}
func kebutuhan(t *testing.T, tanggal string) map[string]KebutuhanRow {
	t.Helper()
	p, err := svc.GetProduksi(tanggal)
	must(t, err)
	if p == nil {
		t.Fatalf("rencana %s tidak ada", tanggal)
	}
	rows, err := svc.KebutuhanRows(p.ID, false)
	must(t, err)
	m := map[string]KebutuhanRow{}
	for _, r := range rows {
		m[r.Kode] = r
	}
	return m
}
func countTx(t *testing.T) int {
	var n int
	must(t, svc.DB.QueryRow("SELECT COUNT(*) FROM transaksi_stok").Scan(&n))
	return n
}
func eq(t *testing.T, label, got, want string) {
	t.Helper()
	if R(got).Cmp(R(want)) != 0 {
		t.Errorf("%s: didapat %s, diharapkan %s", label, got, want)
	}
}

// ---------- Kasus 1: resep bertingkat tanpa hitung ganda ----------
func TestKasus1ResepBertingkat(t *testing.T) {
	g, err := LoadGraph(svc.DB)
	must(t, err)
	need, err := g.ExplodeMenus(map[int64]*big.Rat{idOf(t, "menu", "M-001"): ri(100)}) // 100 Nasi Kotak A
	must(t, err)
	want := map[string]string{ // dihitung manual dari resep contoh
		"BHN-001": "10000", "BHN-010": "3000", "BHN-011": "15000", "BHN-003": "1200", "BHN-004": "800", "BHN-005": "600",
		"BHN-006": "300", "BHN-007": "150", "BHN-008": "330", "BHN-002": "8060", "BHN-013": "1200", "BHN-014": "200",
		"BHN-015": "20", "BHN-009": "100", "BHN-016": "100",
	}
	got := map[string]string{}
	for id, q := range need {
		got[g.Bahan[id].Kode] = Fmt(q, 4)
	}
	if len(got) != len(want) {
		t.Errorf("jumlah bahan %d, diharapkan %d: %v", len(got), len(want), got)
	}
	for k, v := range want {
		eq(t, "bahan "+k, got[k], v)
	}
	// Bumbu Dasar Kuning dipakai Nasi Kuning (200 g/20 porsi) dan Ayam Goreng (400 g/20 porsi): total 3.000 g = 3 resep penuh
	kn, _ := g.MenuToKompNeed(map[int64]*big.Rat{idOf(t, "menu", "M-001"): ri(100)})
	eq(t, "kebutuhan komponen Nasi Kuning (porsi)", Fmt(kn[idOf(t, "komponen", "K-002")], 2), "100")
}

// ---------- Kasus 2: basis resep berbeda (ayam goreng 20 porsi, pesanan 150) ----------
func TestKasus2BasisResep(t *testing.T) {
	g, _ := LoadGraph(svc.DB)
	need, err := g.ExplodeMenus(map[int64]*big.Rat{idOf(t, "menu", "M-002"): ri(150)})
	must(t, err)
	eq(t, "ayam 150 porsi = 7,5 resep x 3000 g", Fmt(need[idOf(t, "bahan", "BHN-011")], 2), "22500")
	// 150 porsi tidak habis dibagi 20: faktor pecahan 7,5 tanpa pembulatan perantara
	eq(t, "telur balado 7,5 resep x 20 butir", Fmt(need[idOf(t, "bahan", "BHN-012")], 2), "150")
}

// ---------- Kasus 3: konversi satuan ----------
func TestKasus3KonversiSatuan(t *testing.T) {
	um, _ := LoadUnits(svc.DB)
	v, err := um.ToUnit(ri(2), "kg", "g", nil)
	must(t, err)
	eq(t, "2 kg -> g", Fmt(v, 2), "2000")
	v, _ = um.ToUnit(ri(1), "L", "mL", nil)
	eq(t, "1 L -> mL", Fmt(v, 2), "1000")
	v, _ = um.ToUnit(ri(3), "sdm", "mL", nil)
	eq(t, "3 sdm -> mL", Fmt(v, 2), "45")
	if _, err := um.ToUnit(ri(500), "g", "mL", nil); err == nil || !IsUserError(err) {
		t.Error("g -> mL tanpa densitas harus ditolak")
	}
	if _, err := um.ToUnit(ri(1), "kg", "pcs", R("0.92")); err == nil {
		t.Error("massa -> jumlah harus ditolak walau ada densitas")
	}
	v, err = um.ToUnit(ri(920), "g", "mL", R("0.92"))
	must(t, err)
	eq(t, "920 g minyak (0,92) -> mL", Fmt(v, 2), "1000")
	// resep yang memaksa konversi g<->mL pada bahan tanpa densitas ditolak; pada minyak (berdensitas) diterima
	k := idOf(t, "komponen", "K-005")
	err = svc.SaveKomponenItem(KompItemIn{KomponenID: k, BahanID: idOf(t, "bahan", "BHN-001"), Qty: ri(1), Satuan: "mL"}, 1)
	if err == nil {
		t.Error("beras dalam mL harus ditolak (tanpa densitas)")
	}
	must(t, svc.SaveKomponenItem(KompItemIn{KomponenID: k, BahanID: idOf(t, "bahan", "BHN-002"), Qty: ri(100), Satuan: "g"}, 1))
	must(t, svc.DeleteKomponenItem(lastItemID(t, k), 1)) // kembalikan resep Nasi Putih
	// pembulatan pembelian: 11.000 g / karung 5.000 g = 2,2 -> 3
	if CeilInt(div(ri(11000), ri(5000))) != 3 || CeilInt(ri(4)) != 4 || CeilInt(R("0.0001")) != 1 || CeilInt(rz()) != 0 {
		t.Error("CeilInt salah")
	}
}
func lastItemID(t *testing.T, k int64) int64 {
	var id int64
	must(t, svc.DB.QueryRow("SELECT MAX(id) FROM komponen_item WHERE komponen_id=?", k).Scan(&id))
	return id
}

// ---------- Kasus 4: perhitungan stok & kemasan ----------
func TestKasus4PerhitunganStok(t *testing.T) {
	cleanPlans(t)
	acara := plusDays(40)
	newOrder(t, acara, map[string]int64{"M-002": 180}) // 180 porsi nasi putih = 18.000 g beras
	res, err := svc.HitungRencana(acara, 1, true)
	must(t, err)
	if res.JumlahBahan == 0 {
		t.Fatal("tidak ada hasil")
	}
	b := kebutuhan(t, acara)["BHN-001"]
	eq(t, "kebutuhan kotor beras", b.Kotor, "18000")
	eq(t, "stok tersedia", b.Tersedia, "7000")
	eq(t, "kebutuhan bersih", b.Bersih, "11000")
	if b.JmlKemasan != 3 {
		t.Errorf("kemasan %d, diharapkan 3 karung (15 kg)", b.JmlKemasan)
	}
	eq(t, "biaya 3 karung x 72.000", b.BiayaEst, "216000")
	// stok lebih besar dari kebutuhan -> kekurangan 0, bukan negatif
	bm := kebutuhan(t, acara)["BHN-016"] // kotak nasi 180 vs stok 300
	eq(t, "bersih bila stok cukup", bm.Bersih, "0")
	if bm.JmlKemasan != 0 {
		t.Error("tidak perlu beli bila stok cukup")
	}
	// stok fisik tidak berkurang oleh perencanaan
	var saldo string
	must(t, svc.DB.QueryRow("SELECT stok_saldo FROM bahan WHERE kode='BHN-001'").Scan(&saldo))
	eq(t, "saldo beras tetap", saldo, "7000")
}

// ---------- Reservasi: stok tidak dihitung dua kali untuk tanggal berbeda ----------
func TestReservasiLintasTanggal(t *testing.T) {
	cleanPlans(t)
	d1, d2 := plusDays(50), plusDays(51)
	newOrder(t, d1, map[string]int64{"M-002": 100}) // beras 10.000 g
	newOrder(t, d2, map[string]int64{"M-002": 100})
	_, err := svc.HitungRencana(d1, 1, true)
	must(t, err)
	_, err = svc.HitungRencana(d2, 1, true)
	must(t, err)
	b1, b2 := kebutuhan(t, d1)["BHN-001"], kebutuhan(t, d2)["BHN-001"]
	eq(t, "d1 tersedia", b1.Tersedia, "7000")
	eq(t, "d1 reservasi", b1.Reservasi, "7000")
	eq(t, "d2 dicadangkan tanggal lebih awal", b2.DicadangkanLain, "7000")
	eq(t, "d2 tersedia = 0 (sudah dicadangkan d1)", b2.Tersedia, "0")
	eq(t, "d2 bersih = seluruh kebutuhan", b2.Bersih, "10000")
	if b2.JmlKemasan != 2 {
		t.Errorf("d2 kemasan %d, diharapkan 2", b2.JmlKemasan)
	}
}

// ---------- Kasus 5: pesanan berubah, stok tidak berkurang dua kali ----------
func TestKasus5PesananBerubah(t *testing.T) {
	cleanPlans(t)
	acara := plusDays(60)
	id := newOrder(t, acara, map[string]int64{"M-001": 100})
	_, err := svc.HitungRencana(acara, 1, true)
	must(t, err)
	eq(t, "ayam 100 porsi", kebutuhan(t, acara)["BHN-011"].Kotor, "15000")
	before := countTx(t)
	var pel int64
	must(t, svc.DB.QueryRow("SELECT pelanggan_id FROM pesanan WHERE id=?", id).Scan(&pel))
	in := OrderIn{PelangganID: pel, TglPesan: svc.Today(), TglAcara: acara, TglProduksi: acara, Jenis: "NASI_KOTAK",
		Items: []OrderItemIn{{MenuID: idOf(t, "menu", "M-001"), Porsi: 150}}}
	must(t, svc.UpdatePesanan(id, in, 1, false, "")) // otomatis menghitung ulang
	eq(t, "ayam 150 porsi (dihitung ulang)", kebutuhan(t, acara)["BHN-011"].Kotor, "22500")
	// hitung ulang berkali-kali: hasil sama, tidak ada baris dobel
	for i := 0; i < 3; i++ {
		_, err = svc.HitungRencana(acara, 1, false)
		must(t, err)
	}
	eq(t, "ayam tetap setelah hitung ulang", kebutuhan(t, acara)["BHN-011"].Kotor, "22500")
	if countTx(t) != before {
		t.Errorf("transaksi stok bertambah (%d -> %d) padahal hanya perencanaan", before, countTx(t))
	}
	var saldo string
	svc.DB.QueryRow("SELECT stok_saldo FROM bahan WHERE kode='BHN-011'").Scan(&saldo)
	eq(t, "stok ayam tidak berubah", saldo, "5000")
	d, _ := svc.GetPesanan(id)
	if len(d.Riwayat) < 2 || !strings.Contains(d.Riwayat[0].Ringkasan, "100 → 150") {
		t.Errorf("riwayat perubahan tidak mencatat 100 → 150: %+v", d.Riwayat)
	}
	// membatalkan pesanan: tidak lagi ikut perhitungan
	must(t, svc.BatalkanPesanan(id, 1, false, "dibatalkan pelanggan"))
	if k := kebutuhan(t, acara); len(k) != 0 {
		t.Errorf("pesanan batal masih dihitung: %d bahan", len(k))
	}
}

// ---------- Kasus 6: batas perubahan H-2 ----------
func TestKasus6BatasH2(t *testing.T) {
	cases := []struct {
		today, acara string
		boleh        bool
		ket          string
	}{
		{"2026-11-05", "2026-11-10", true, "H-5 (lebih dari dua hari)"},
		{"2026-11-07", "2026-11-10", true, "H-3"},
		{"2026-11-08", "2026-11-10", true, "tepat H-2 (batas) masih boleh"},
		{"2026-11-09", "2026-11-10", false, "H-1 ditolak"},
		{"2026-11-10", "2026-11-10", false, "hari-H ditolak"},
		{"2026-11-12", "2026-11-10", false, "setelah acara ditolak"},
		{"2026-03-01", "2026-03-03", true, "lintas bulan (28 hari) H-2"},
		{"2026-12-30", "2027-01-01", true, "lintas tahun H-2"},
	}
	for _, c := range cases {
		got, err := BolehUbah(c.today, c.acara)
		must(t, err)
		if got != c.boleh {
			t.Errorf("%s: today=%s acara=%s boleh=%v, diharapkan %v", c.ket, c.today, c.acara, got, c.boleh)
		}
	}
	// tingkat layanan: acara H-1 ditolak, H-2 diterima, override Admin dengan alasan diterima & tercatat
	cleanPlans(t)
	var pel int64
	must(t, svc.DB.QueryRow("SELECT id FROM pelanggan LIMIT 1").Scan(&pel))
	mk := func(acara string) (int64, OrderIn) {
		id := newOrder(t, acara, map[string]int64{"M-001": 50})
		return id, OrderIn{PelangganID: pel, TglPesan: svc.Today(), TglAcara: acara, TglProduksi: acara, Jenis: "NASI_KOTAK",
			Items: []OrderItemIn{{MenuID: idOf(t, "menu", "M-001"), Porsi: 75}}}
	}
	idH1, inH1 := mk(plusDays(1))
	err := svc.UpdatePesanan(idH1, inH1, 1, false, "")
	if err == nil || !IsUserError(err) || !strings.Contains(err.Error(), "H-2") {
		t.Errorf("perubahan H-1 harus ditolak dengan pesan H-2: %v", err)
	}
	if svc.BatalkanPesanan(idH1, 1, false, "x") == nil {
		t.Error("pembatalan H-1 tanpa otorisasi harus ditolak")
	}
	if svc.UpdatePesanan(idH1, inH1, 1, true, "  ") == nil {
		t.Error("otorisasi khusus tanpa alasan harus ditolak")
	}
	must(t, svc.UpdatePesanan(idH1, inH1, 1, true, "pelanggan menambah peserta, bahan masih cukup"))
	d, _ := svc.GetPesanan(idH1)
	if !d.Riwayat[0].Khusus || d.Items[0].Porsi != 75 {
		t.Errorf("otorisasi khusus tidak tercatat: %+v", d.Riwayat[0])
	}
	idH2, inH2 := mk(plusDays(2))
	must(t, svc.UpdatePesanan(idH2, inH2, 1, false, ""))
	d2, _ := svc.GetPesanan(idH2)
	if d2.Riwayat[0].Khusus {
		t.Error("perubahan tepat H-2 tidak boleh ditandai otorisasi khusus")
	}
	// validasi input
	bad := inH2
	bad.TglProduksi = plusDays(5)
	if svc.UpdatePesanan(idH2, bad, 1, false, "") == nil {
		t.Error("tanggal produksi setelah acara harus ditolak")
	}
	bad = inH2
	bad.Items = []OrderItemIn{{MenuID: 1, Porsi: 0}}
	if svc.UpdatePesanan(idH2, bad, 1, false, "") == nil {
		t.Error("porsi 0 harus ditolak")
	}
}

// ---------- Kasus 7: harga berubah; riwayat & HPP historis aman ----------
func TestKasus7HargaBerubah(t *testing.T) {
	menu := idOf(t, "menu", "M-001")
	ayam := idOf(t, "bahan", "BHN-011")
	h0, err := svc.HitungHPP(menu, HargaTerakhir)
	must(t, err)
	snap1, err := svc.SimpanHPP(menu, HargaTerakhir, 1)
	must(t, err)
	r0, _ := svc.RiwayatHarga(ayam, "", "")
	must(t, svc.UbahHarga(ayam, ri(40000), svc.Today(), 1)) // naik dari 38.000 ke 40.000
	r1, _ := svc.RiwayatHarga(ayam, "", "")
	if len(r1) != len(r0)+1 || r1[0].Harga != "40000.00" {
		t.Errorf("riwayat harga harus bertambah 1 baris: %d -> %d", len(r0), len(r1))
	}
	for i := range r0 { // baris lama tidak berubah
		if r1[i+1] != r0[i] {
			t.Errorf("baris riwayat lama berubah: %+v vs %+v", r1[i+1], r0[i])
		}
	}
	if svc.UbahHarga(ayam, ri(40000), svc.Today(), 1) == nil {
		t.Error("harga sama dengan terakhir harus ditolak")
	}
	h1, _ := svc.HitungHPP(menu, HargaTerakhir)
	if R(h1.PerPorsi).Cmp(R(h0.PerPorsi)) <= 0 {
		t.Errorf("HPP baru harus naik: %s -> %s", h0.PerPorsi, h1.PerPorsi)
	}
	// selisih = 150 g ayam per porsi x (40 - 38) = 300
	eq(t, "kenaikan HPP/porsi", Fmt(sub(R(h1.PerPorsi), R(h0.PerPorsi)), 2), "300")
	// HPP rata-rata tertimbang tidak terpengaruh perubahan harga manual (belum ada pembelian)
	ra, _ := svc.HitungHPP(menu, HargaRataRata)
	rb, _ := svc.HitungHPP(menu, HargaRataRata)
	eq(t, "HPP rata-rata stabil", ra.PerPorsi, rb.PerPorsi)
	// snapshot lama tidak berubah
	old, err := svc.GetSnapshotHPP(snap1)
	must(t, err)
	eq(t, "snapshot lama tetap", old.HPP, h0.PerPorsi)
	// total rincian komponen = total rincian bahan = HPP
	sum := rz()
	for _, k := range h1.Komponen {
		sum = add(sum, R(k.Biaya))
	}
	eq(t, "jumlah biaya komponen = HPP", Fmt(sum, 4), h1.PerPorsi)
	sum = rz()
	for _, b := range h1.Bahan {
		sum = add(sum, R(b.Biaya))
	}
	eq(t, "jumlah biaya bahan = HPP", Fmt(sum, 4), h1.PerPorsi)
	// pembelian memperbarui harga rata-rata tertimbang: (5000 x 36,8 + 2000 x 40) / 7000 = 37,714286
	_, _, err = svc.CatatPembelian(PembelianIn{Tanggal: svc.Today(), Pemasok: "Uji", Items: []PembelianItemIn{{BahanID: ayam, Jml: ri(2), Harga: ri(40000)}}}, 1)
	must(t, err)
	var avg, saldo string
	svc.DB.QueryRow("SELECT harga_rata, stok_saldo FROM bahan WHERE id=?", ayam).Scan(&avg, &saldo)
	eq(t, "harga rata-rata tertimbang", avg, "37.714286")
	eq(t, "stok ayam bertambah 2 kg", saldo, "7000")
	r2, _ := svc.RiwayatHarga(ayam, "", "")
	if len(r2) != len(r1) {
		t.Error("pembelian dengan harga sama dengan harga terakhir tidak boleh menambah riwayat harga")
	}
}

// ---------- Kasus 8: pemakaian aktual vs rencana ----------
func TestKasus8PemakaianAktual(t *testing.T) {
	cleanPlans(t)
	acara := plusDays(70)
	newOrder(t, acara, map[string]int64{"M-002": 40})
	_, err := svc.HitungRencana(acara, 1, true)
	must(t, err)
	k := kebutuhan(t, acara)
	eq(t, "rencana beras 40 porsi", k["BHN-001"].Kotor, "4000")
	eq(t, "rencana kotak", k["BHN-016"].Kotor, "40")
	// pemakaian melebihi saldo ditolak seluruhnya (rollback), stok utuh
	before := countTx(t)
	err = svc.CatatPemakaian(acara, map[int64]*big.Rat{idOf(t, "bahan", "BHN-001"): ri(99999)}, 1)
	if err == nil || !IsUserError(err) {
		t.Fatalf("pemakaian > saldo harus ditolak: %v", err)
	}
	if countTx(t) != before {
		t.Error("penolakan harus rollback penuh")
	}
	p, _ := svc.GetProduksi(acara)
	if p.Status != "RENCANA" {
		t.Error("status tidak boleh berubah pada kegagalan")
	}
	// pencatatan sah: beras aktual 4.200 (lebih), kotak aktual 38 (kurang), sisanya = rencana
	aktual := map[int64]*big.Rat{idOf(t, "bahan", "BHN-001"): ri(4200), idOf(t, "bahan", "BHN-016"): ri(38)}
	must(t, svc.CatatPemakaian(acara, aktual, 1))
	var saldo string
	svc.DB.QueryRow("SELECT stok_saldo FROM bahan WHERE kode='BHN-001'").Scan(&saldo)
	eq(t, "stok beras = 7000 - 4200", saldo, "2800")
	// pencatatan kedua ditolak (tidak mengurangi dua kali)
	n := countTx(t)
	if svc.CatatPemakaian(acara, aktual, 1) == nil {
		t.Error("pemakaian kedua kali harus ditolak")
	}
	if countTx(t) != n {
		t.Error("pemakaian ganda membuat transaksi")
	}
	if _, err := svc.HitungRencana(acara, 1, false); err == nil {
		t.Error("produksi selesai tidak boleh dihitung ulang")
	}
	lap, err := svc.LaporanPemakaian(acara)
	must(t, err)
	got := map[string]PemakaianRow{}
	for _, r := range lap.Rows {
		got[r.Kode] = r
	}
	eq(t, "selisih beras", got["BHN-001"].Selisih, "200")
	if got["BHN-001"].Ket != "LEBIH" || got["BHN-016"].Ket != "KURANG" || got["BHN-011"].Ket != "SESUAI" {
		t.Errorf("keterangan selisih salah: %+v %+v %+v", got["BHN-001"], got["BHN-016"], got["BHN-011"])
	}
	eq(t, "selisih biaya beras 200 g x 14,4", got["BHN-001"].SelisihBiaya, "2880")
	// pesanan menjadi DIPRODUKSI dan tidak bisa diubah
	var st string
	svc.DB.QueryRow("SELECT status FROM pesanan WHERE tanggal_produksi=?", acara).Scan(&st)
	if st != "DIPRODUKSI" {
		t.Errorf("status pesanan %s", st)
	}
	// konsistensi: saldo bahan == jumlah buku besar
	if diff, err := svc.CekKonsistensiStok(); err != nil || len(diff) != 0 {
		t.Errorf("saldo tidak konsisten dengan buku besar: %v %v", diff, err)
	}
}

// ---------- Siklus resep, penyesuaian stok, penghapusan ----------
func TestSiklusResep(t *testing.T) {
	k1, k2 := idOf(t, "komponen", "K-001"), idOf(t, "komponen", "K-002") // K-002 sudah memakai K-001
	err := svc.SaveKomponenItem(KompItemIn{KomponenID: k1, SubID: k2, Qty: ri(10), Satuan: "porsi"}, 1)
	if err == nil || !strings.Contains(err.Error(), "Siklus") {
		t.Errorf("siklus tidak tertolak: %v", err)
	}
	if svc.SaveKomponenItem(KompItemIn{KomponenID: k1, SubID: k1, Qty: ri(10), Satuan: "g"}, 1) == nil {
		t.Error("komponen memakai dirinya sendiri harus ditolak")
	}
	g, _ := LoadGraph(svc.DB)
	if _, err := g.TopoOrder(); err != nil {
		t.Error("graf harus tetap DAG setelah penolakan")
	}
	// satuan tidak sejenis pada sub-komponen (K-001 berhasil dalam g; porsi ditolak)
	if svc.SaveKomponenItem(KompItemIn{KomponenID: idOf(t, "komponen", "K-005"), SubID: k1, Qty: ri(1), Satuan: "porsi"}, 1) == nil {
		t.Error("porsi untuk komponen berbasis gram harus ditolak")
	}
	// versi resep naik & tercatat
	var v1 int
	svc.DB.QueryRow("SELECT versi FROM komponen WHERE id=?", k2).Scan(&v1)
	must(t, svc.SaveKomponenItem(KompItemIn{KomponenID: k2, BahanID: idOf(t, "bahan", "BHN-008"), Qty: ri(25), Satuan: "g"}, 1))
	var v2 int
	svc.DB.QueryRow("SELECT versi FROM komponen WHERE id=?", k2).Scan(&v2)
	if v2 != v1+1 {
		t.Errorf("versi %d -> %d", v1, v2)
	}
	must(t, svc.SaveKomponenItem(KompItemIn{KomponenID: k2, BahanID: idOf(t, "bahan", "BHN-008"), Qty: ri(20), Satuan: "g"}, 1))
}

func TestStokDanPenghapusan(t *testing.T) {
	b := idOf(t, "bahan", "BHN-009")
	if svc.PenyesuaianStok(b, ri(-5), svc.Today(), "x", 1) == nil {
		t.Error("saldo negatif harus ditolak")
	}
	if svc.PenyesuaianStok(b, ri(100), svc.Today(), " ", 1) == nil {
		t.Error("alasan wajib")
	}
	must(t, svc.PenyesuaianStok(b, ri(2900), svc.Today(), "stok opname: bahan tumpah", 1))
	var saldo string
	svc.DB.QueryRow("SELECT stok_saldo FROM bahan WHERE id=?", b).Scan(&saldo)
	eq(t, "saldo setelah opname", saldo, "2900")
	// bahan yang sudah dipakai tidak boleh dihapus
	if err := svc.DeleteBahan(b); err == nil || !IsUserError(err) {
		t.Errorf("bahan terpakai harus tidak bisa dihapus: %v", err)
	}
	// bahan baru tanpa pemakaian boleh dihapus; kode duplikat ditolak
	id, err := svc.CreateBahan(BahanIn{Kode: "TST-1", Nama: "Uji", Kategori: "Uji", SatuanDasar: "g", SatuanBeli: "kg", IsiKemasan: ri(1000), HargaKemasan: ri(10000)}, 1)
	must(t, err)
	if _, err := svc.CreateBahan(BahanIn{Kode: "TST-1", Nama: "Dup", Kategori: "Uji", SatuanDasar: "g", SatuanBeli: "kg", IsiKemasan: ri(1000), HargaKemasan: ri(1)}, 1); err == nil {
		t.Error("kode duplikat harus ditolak")
	}
	if _, err := svc.CreateBahan(BahanIn{Kode: "TST-2", Nama: "Uji", Kategori: "Uji", SatuanDasar: "kg", SatuanBeli: "kg", IsiKemasan: ri(1), HargaKemasan: ri(1)}, 1); err == nil {
		t.Error("satuan dasar bukan satuan dasar dimensi harus ditolak")
	}
	if _, err := svc.CreateBahan(BahanIn{Kode: "TST-3", Nama: "Uji", Kategori: "Uji", SatuanDasar: "g", SatuanBeli: "kg", IsiKemasan: rz(), HargaKemasan: ri(1)}, 1); err == nil {
		t.Error("isi kemasan 0 harus ditolak")
	}
	must(t, svc.DeleteBahan(id))
}

func TestMenuKomponenHapus(t *testing.T) {
	if svc.DeleteMenu(idOf(t, "menu", "M-001")) == nil {
		t.Error("menu yang dipakai pesanan tidak boleh dihapus")
	}
	if svc.DeleteKomponen(idOf(t, "komponen", "K-001")) == nil {
		t.Error("komponen yang dipakai resep lain tidak boleh dihapus")
	}
	kid, err := svc.SaveKomponen(0, KomponenIn{Kode: "K-TST", Nama: "Uji", SatuanHasil: "porsi", YieldQty: ri(10)}, 1)
	must(t, err)
	if _, err := svc.SaveKomponen(0, KomponenIn{Kode: "K-TST", Nama: "Dup", SatuanHasil: "porsi", YieldQty: ri(10)}, 1); err == nil {
		t.Error("kode komponen duplikat harus ditolak")
	}
	if _, err := svc.SaveKomponen(0, KomponenIn{Kode: "K-X", Nama: "Nol", SatuanHasil: "porsi", YieldQty: rz()}, 1); err == nil {
		t.Error("yield 0 harus ditolak")
	}
	must(t, svc.DeleteKomponen(kid))
}
