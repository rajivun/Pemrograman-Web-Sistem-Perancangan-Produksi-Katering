#!/usr/bin/env python3
"""Uji ujung-ke-ujung fitur katering lewat HTTP (hanya pustaka standar Python).
Pemakaian: BASE=http://localhost:8080 EMAIL=... PASS=... DB_CHECK="mariadb -uroot katering_dapur_ibu -N -e" python3 tests/e2e_app.py
PERHATIAN: menulis data uji ke database (bahan TST-*, pesanan uji, pemakaian) -> jalankan pada database demo,
setelah mengimpor sql/003_data_contoh.sql dan SEBELUM memakai aplikasi untuk data nyata."""
import os, re, subprocess, sys, urllib.parse, urllib.request, http.cookiejar, datetime

BASE = os.environ.get("BASE", "http://localhost:8080"); EMAIL = os.environ.get("EMAIL", "admin@dapuribu.id"); PASS = os.environ.get("PASS", "Rahasia#2026")
DB = os.environ.get("DB_CHECK", "")
ok = bad = 0

def check(label, cond, extra=""):
    global ok, bad
    if cond: ok += 1; print(f"  [LULUS] {label}")
    else: bad += 1; print(f"  [GAGAL] {label} {extra}")

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *a, **k): return None

def opener(follow=True):
    jar = http.cookiejar.CookieJar()
    h = [urllib.request.HTTPCookieProcessor(jar)] + ([] if follow else [NoRedirect()])
    return urllib.request.build_opener(*h), jar

def req(op, method, path, data=None):
    body = urllib.parse.urlencode(data, doseq=True).encode() if data is not None else None
    try:
        r = op.open(urllib.request.Request(BASE + path, data=body, method=method), timeout=15)
        return r.status, r.read().decode(), r.geturl()
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode(), e.geturl()

def sql(q):
    if not DB: return None
    return subprocess.run(DB.split() + [q], capture_output=True, text=True).stdout.strip()

op, jar = opener()
def get(p): return req(op, "GET", p)
CSRF = ""
def post(p, **d):
    d = dict(d); d["_csrf"] = CSRF
    return req(op, "POST", p, d)
def day(n): return (datetime.date.today() + datetime.timedelta(days=n)).isoformat()
def num(s): return s  # penanda: angka ditampilkan format Indonesia (titik ribuan)

print("1. Proteksi: semua halaman butuh login")
anon, _ = opener(follow=False)
pages = ["/dashboard", "/bahan", "/bahan/1", "/menu", "/komponen", "/pesanan", "/produksi", "/kebutuhan", "/pembelian", "/stok", "/hpp", "/laporan", "/laporan/pemakaian", "/satuan"]
codes = {p: req(anon, "GET", p)[0] for p in pages}
check("semua halaman -> 303 ke /login tanpa session", all(c == 303 for c in codes.values()), str(codes))
check("POST tanpa login -> 303", req(anon, "POST", "/bahan/baru", {"kode": "x"})[0] == 303)

print("2. Login")
s, body, _ = get("/login"); tok = re.search(r'name="_csrf" value="([^"]+)"', body).group(1)
s, body, url = req(op, "POST", "/login", {"_csrf": tok, "email": EMAIL, "password": PASS})
check("login berhasil -> dashboard", s == 200 and url.endswith("/dashboard"), f"{s} {url}")
CSRF = re.search(r'name="_csrf" value="([^"]+)"', body).group(1)
check("dashboard menampilkan data nyata (Pesanan Aktif, Stok)", "Pesanan Aktif" in body and "Nilai Persediaan" in body)
check("POST tanpa token CSRF -> 403", req(op, "POST", "/bahan/baru", {"kode": "x"})[0] == 403)

print("3. Bahan baku: CRUD & aturan")
base = dict(kode="TST-01", nama="Tepung Uji", kategori="Uji", satuan_dasar="g", satuan_beli="kg", isi_kemasan="1000", harga="12000", stok_awal="2000")
s, body, url = post("/bahan/baru", **base)
bid = re.search(r"/bahan/(\d+)$", url)
check("tambah bahan -> halaman detail", s == 200 and bid and "Tepung Uji" in body, f"{s} {url}")
bid = bid.group(1) if bid else "0"
check("stok awal 2.000 g tercatat", "2.000 g" in body)
s, body, _ = post("/bahan/baru", **base); check("kode duplikat ditolak (422 + pesan)", s == 422 and "duplikat" in body.lower(), str(s))
s, body, _ = post("/bahan/baru", **{**base, "kode": "TST-X", "isi_kemasan": "abc"}); check("isi kemasan bukan angka ditolak", s == 422 and "angka" in body)
s, body, _ = post("/bahan/baru", **{**base, "kode": "TST-Y", "satuan_dasar": "kg"}); check("satuan dasar non-dasar (kg) ditolak", s == 422 and "satuan dasar" in body.lower())
s, body, _ = post("/bahan/baru", **{**base, "kode": "TST-Z", "isi_kemasan": "0"}); check("isi kemasan 0 ditolak", s == 422)
s, body, _ = post(f"/bahan/{bid}/ubah", kode="TST-01", nama="Tepung Uji Ubah", kategori="Uji", satuan_dasar="g", satuan_beli="kg", isi_kemasan="1000", aktif="1", stok_min="500")
check("ubah bahan berhasil", s == 200 and "Tepung Uji Ubah" in body and "diperbarui" in body)
s, body, _ = post(f"/bahan/{bid}/harga", harga="13000", tanggal=day(0))
check("ubah harga -> riwayat menambah baris (12.000 & 13.000)", "Rp 13.000" in body and "Rp 12.000" in body, "")
s, body, _ = post(f"/bahan/{bid}/harga", harga="13000", tanggal=day(0)); check("harga sama ditolak", "sama dengan harga terakhir" in body)
s, body, _ = post(f"/bahan/{bid}/hapus"); check("bahan dengan riwayat/stok tidak boleh dihapus", "tidak boleh dihapus" in body)
s, body, _ = post(f"/bahan/{bid}/aktif", aktif="0"); check("nonaktifkan bahan", "dinonaktifkan" in body)
s, body, url = post("/bahan/baru", **{**base, "kode": "TST-02", "stok_awal": ""}); bid2 = url.rsplit("/", 1)[1]
s, body, _ = post(f"/bahan/{bid2}/hapus"); check("bahan baru yang belum dipakai dapat dihapus", s == 200 and "dihapus" in body and "TST-02" not in body)
s, body, _ = get("/bahan?q=Beras"); check("pencarian bahan", "BHN-001" in body and "BHN-002" not in body)

print("4. Satuan & konversi")
s, body, _ = get("/satuan?qty=18000&dari=g&ke=kg&bahan="); check("18.000 g = 18 kg", "<strong>18 kg</strong>" in body)
s, body, _ = get("/satuan?qty=500&dari=g&ke=mL&bahan="); check("g -> mL tanpa densitas ditolak", "densitas" in body)
minyak = sql("SELECT id FROM bahan WHERE kode='BHN-002'") or "2"
s, body, _ = get(f"/satuan?qty=920&dari=g&ke=mL&bahan={minyak}"); check("920 g minyak (densitas 0,92) = 1.000 mL", "<strong>1.000 mL</strong>" in body)
s, body, _ = post("/satuan", kode="ikt", nama="ikat uji", dimensi="JUMLAH", faktor="1"); check("tambah satuan", "Satuan ditambahkan" in body)
s, body, _ = post("/satuan/ikt/hapus"); check("hapus satuan tak terpakai", "Satuan dihapus" in body)
s, body, _ = post("/satuan/g/hapus"); check("satuan terpakai tidak dapat dihapus", "masih dipakai" in body)

print("5. Resep bertingkat")
s, body, _ = get("/komponen/2"); check("pohon resep Nasi Kuning memuat Bumbu Dasar Kuning (bertingkat)", "Bumbu Dasar Kuning" in body and "Beras" in body)
s, body, _ = post("/komponen/1/item", jenis="komponen", sub_id="2", qty="10", satuan="g"); check("siklus resep (K-001 memakai K-002) ditolak", "Siklus" in body or "siklus" in body or "tidak sejenis" in body, "")
s, body, _ = post("/komponen/1/item", jenis="komponen", sub_id="1", qty="10", satuan="g"); check("komponen memakai dirinya sendiri ditolak", "Siklus" in body or "siklus" in body)
s, body, _ = post("/komponen/5/item", jenis="bahan", bahan_id="1", qty="1", satuan="mL"); check("beras dalam mL (tanpa densitas) ditolak", "densitas" in body)
v0 = sql("SELECT versi FROM komponen WHERE id=2")
s, body, _ = post("/komponen/2/item", jenis="bahan", bahan_id=sql("SELECT id FROM bahan WHERE kode='BHN-008'") or "8", qty="25", satuan="g"); check("ubah jumlah garam di resep", "Baris resep disimpan" in body)
if DB: check("versi resep naik", int(sql("SELECT versi FROM komponen WHERE id=2")) == int(v0) + 1)
post("/komponen/2/item", jenis="bahan", bahan_id=sql("SELECT id FROM bahan WHERE kode='BHN-008'") or "8", qty="20", satuan="g")
s, body, url = post("/komponen/baru", kode="K-TST", nama="Komponen Uji", yield_="10", satuan_hasil="porsi", catatan=""); check("yield wajib (nama field salah -> ditolak)", s == 422)
s, body, url = post("/komponen/baru", kode="K-TST", nama="Komponen Uji", **{"yield": "10"}, satuan_hasil="porsi", catatan="")
check("tambah komponen", s == 200 and "Komponen Uji" in body)
kid = url.rsplit("/", 1)[1]
s, body, _ = post(f"/komponen/{kid}/hapus"); check("hapus komponen yang belum dipakai", "Komponen dihapus" in body)
s, body, _ = post("/menu/1/hapus"); check("menu yang dipakai pesanan tidak boleh dihapus", "tidak boleh dihapus" in body)

print("6. Pesanan & batas H-2")
mk = dict(pelanggan_id="1", jenis="NASI_KOTAK", tgl_pesan=day(0), tgl_acara=day(30), tgl_produksi="", catatan="uji e2e", menu_id=["1", "", "", "", "", ""], porsi=["100", "", "", "", "", ""])
s, body, url = post("/pesanan/baru", **mk); oid = re.search(r"/pesanan/(\d+)$", url)
check("buat pesanan (menu A, 100 porsi)", s == 200 and oid and "tersimpan" in body, f"{s} {url}")
oid = oid.group(1)
s, body, _ = post("/pesanan/baru", **{**mk, "menu_id": ["1", "1", "", "", "", ""], "porsi": ["10", "20", "", "", "", ""]}); check("menu sama dua kali ditolak", s == 422 and "Menu yang sama" in body)
s, body, _ = post("/pesanan/baru", **{**mk, "porsi": ["0", "", "", "", "", ""]}); check("porsi 0 ditolak", s == 422 and "lebih dari 0" in body)
s, body, _ = post("/pesanan/baru", **{**mk, "tgl_acara": day(-5)}); check("acara sebelum tanggal pesan ditolak", s == 422)
s, body, _ = post("/pesanan/baru", **{**mk, "menu_id": ["", "", "", "", "", ""], "porsi": [""] * 6}); check("pesanan tanpa menu ditolak", s == 422 and "minimal satu menu" in body)
s, body, _ = post(f"/pesanan/{oid}/ubah", **{**mk, "porsi": ["150", "", "", "", "", ""]}); check("ubah 100 -> 150 sebelum batas H-2", "diperbarui" in body and "100 → 150" in body, "")
# pesanan buatan tes sendiri agar tidak bergantung pada tanggal data contoh
def buat(acara, porsi="50"):
    d = dict(mk, tgl_pesan=day(0), tgl_acara=acara, tgl_produksi=acara, catatan="uji batas", menu_id=["1", "", "", "", "", ""], porsi=[porsi, "", "", "", "", ""])
    s, body, url = post("/pesanan/baru", **d)
    return re.search(r"/pesanan/(\d+)$", url).group(1), d
h1, d_h1 = buat(day(1)); h2, d_h2 = buat(day(2)); h0, d_h0 = buat(day(0)); h3, d_h3 = buat(day(3))
s, body, _ = post(f"/pesanan/{h1}/ubah", **{**d_h1, "porsi": ["75", "", "", "", "", ""]}); check("H-1: perubahan ditolak (pesan menyebut H-2)", "Perubahan ditolak" in body and "H-2" in body, f"{s}")
s, body, _ = post(f"/pesanan/{h0}/ubah", **{**d_h0, "porsi": ["75", "", "", "", "", ""]}); check("hari-H: perubahan ditolak", "Perubahan ditolak" in body)
s, body, _ = post(f"/pesanan/{h1}/ubah", **{**d_h1, "porsi": ["75", "", "", "", "", ""], "alasan": "  ", "otorisasi": "1"}); check("otorisasi khusus tanpa alasan ditolak", "Alasan otorisasi khusus wajib" in body)
s, body, _ = post(f"/pesanan/{h1}/ubah", **{**d_h1, "porsi": ["75", "", "", "", "", ""], "alasan": "pelanggan menambah peserta", "otorisasi": "1"}); check("H-1 dengan otorisasi khusus + alasan diterima & tercatat", "diperbarui" in body and "otorisasi khusus" in body)
s, body, _ = post(f"/pesanan/{h2}/ubah", **{**d_h2, "porsi": ["75", "", "", "", "", ""]}); check("tepat H-2 (batas): diterima tanpa otorisasi", "diperbarui" in body and "otorisasi khusus" not in body)
s, body, _ = post(f"/pesanan/{h3}/ubah", **{**d_h3, "porsi": ["75", "", "", "", "", ""]}); check("H-3: diterima", "diperbarui" in body)
s, body, _ = post(f"/pesanan/{h0}/batal", alasan="uji", otorisasi=""); check("pembatalan hari-H tanpa otorisasi ditolak", "Perubahan ditolak" in body)
s, body, _ = post(f"/pesanan/{h3}/batal", alasan="uji pembatalan"); check("pembatalan H-3 diterima", "dibatalkan" in body)
s, body, _ = post(f"/pesanan/{oid}/batal", alasan=""); check("batal tanpa alasan ditolak", "Alasan pembatalan wajib" in body)
s, body, _ = get("/pesanan?status=DIKONFIRMASI&q=PSN"); check("daftar pesanan memuat batas ubah & status Terkunci", "Terkunci" in body and "Dikonfirmasi" in body)
s, body, _ = get(f"/pesanan/{oid}"); check("detail pesanan: estimasi biaya bahan baku & riwayat", "Estimasi Biaya Bahan Baku" in body and "Riwayat Perubahan" in body)

print("7. Perencanaan produksi, kebutuhan bahan & daftar belanja (tanggal acara H+5 data contoh: 550 porsi)")
d5 = (sql("SELECT DATE_FORMAT(p.tanggal_produksi,'%Y-%m-%d') FROM pesanan p JOIN pesanan_item pi ON pi.pesanan_id=p.id WHERE p.status='DIKONFIRMASI' GROUP BY p.tanggal_produksi HAVING SUM(pi.porsi)=550 LIMIT 1") or day(5))
print("   (tanggal produksi data contoh dengan total 550 porsi:", d5 + ")")
s, body, url = post("/produksi/hitung", tanggal=d5); check("hitung kebutuhan tanggal H+5", s == 200 and "dihitung" in body, f"{s} {url}")
check("ringkasan menu: 550 porsi", ">550<" in body)
if DB:
    beras0 = sql("SELECT stok_saldo FROM bahan WHERE kode='BHN-001'")
    check("stok fisik tidak berubah oleh perencanaan", beras0.startswith("7000"), beras0)
s, body, _ = get(f"/kebutuhan?tanggal={d5}")
# beras: nasi kuning (300+150)/20 x 2000 = 45.000 + nasi putih 100/20 x 2000 = 10.000 => 55.000 g; stok 7.000; bersih 48.000; 9,6 -> 10 karung
check("kebutuhan kotor beras 55.000 g", "55.000 g" in body)
check("kebutuhan bersih beras 48.000", "48.000" in body)
check("dibulatkan ke atas: 10 karung (bukan 9,6)", "10 karung" in body)
check("daftar belanja & total estimasi tampil", "Daftar Belanja" in body and "Total estimasi" in body)
s, body, _ = post(f"/produksi/{d5}/hitung", kembali="kebutuhan"); check("hitung ulang idempoten (tanpa transaksi stok)", "dihitung ulang" in body and "55.000 g" in body)
n_tx = sql("SELECT COUNT(*) FROM transaksi_stok")
s, body, _ = post(f"/produksi/{d5}/hitung"); s, body, _ = post(f"/produksi/{d5}/hitung")
if DB: check("hitung ulang berkali-kali tidak menambah transaksi stok", sql("SELECT COUNT(*) FROM transaksi_stok") == n_tx)
s, body, _ = get(f"/pembelian/baru?tanggal={d5}"); check("form pembelian terisi dari daftar belanja", 'name="jml"' in body and "Dari daftar belanja" in body)
s, body, _ = get(f"/produksi/{day(3)}"); check("halaman rencana tanggal lain (belum dihitung) tampil", "Belum dihitung" in body or "Hitung Kebutuhan" in body)
s, body, _ = post("/produksi/hitung", tanggal="bukan-tanggal"); check("tanggal tidak valid ditolak", "tidak valid" in body)
s, body, _ = get(f"/produksi/{d5}/pemakaian"); check("form pemakaian tampil dengan peringatan", "mengurangi stok" in body)
s, body, _ = post(f"/produksi/{d5}/pemakaian", aktual_1="55500"); check("pemakaian ditolak bila stok fisik tidak cukup (belum dibeli)", "tidak cukup" in body)
if DB: check("penolakan pemakaian tidak mengubah stok (rollback)", sql("SELECT stok_saldo FROM bahan WHERE kode='BHN-001'").startswith("7000"))

print("8. Pembelian & stok")
b1 = sql("SELECT id FROM bahan WHERE kode='BHN-001'") or "1"
s, body, url = post("/pembelian/baru", tanggal=day(0), pemasok="Toko Uji", catatan="", ref=d5, bahan_id=[b1, ""] + [""] * 8, jml=["10", ""] + [""] * 8, harga=["72000", ""] + [""] * 8)
check("catat pembelian 10 karung beras", s == 200 and "dicatat" in body and "+ 50.000 g" in body, f"{s} {url[-30:]}")
if DB: check("stok beras = 7.000 + 50.000", sql("SELECT stok_saldo FROM bahan WHERE kode='BHN-001'").startswith("57000"))
if DB: check("daftar belanja beras otomatis diperbarui (0 kemasan)", sql(f"SELECT k.jml_kemasan FROM produksi_kebutuhan k JOIN produksi p ON p.id=k.produksi_id WHERE p.tanggal_produksi='{d5}' AND k.bahan_id={b1}") == "0")
s, body, _ = post("/pembelian/baru", tanggal=day(0), pemasok="", catatan="", ref="", bahan_id=[b1] + [""] * 9, jml=["0"] + [""] * 9, harga=["1"] + [""] * 9); check("jumlah kemasan 0 ditolak", s == 422)
s, body, _ = post("/pembelian/baru", tanggal=day(0), pemasok="", catatan="", ref="", bahan_id=[""] * 10, jml=[""] * 10, harga=[""] * 10); check("pembelian tanpa item ditolak", s == 422 and "minimal satu" in body)
s, body, _ = post("/stok/penyesuaian", bahan_id=b1, saldo="-5", tanggal=day(0), alasan="x"); check("saldo negatif ditolak", "negatif" in body)
s, body, _ = post("/stok/penyesuaian", bahan_id=b1, saldo="57000", tanggal=day(0), alasan=""); check("alasan penyesuaian wajib", "Alasan" in body)
# lengkapi stok semua bahan agar pemakaian dapat dicatat
ids = (sql("SELECT GROUP_CONCAT(id) FROM bahan WHERE kode LIKE 'BHN-%'") or ",".join(map(str, range(1, 17)))).split(",")
for i in ids: post("/stok/penyesuaian", bahan_id=i, saldo="100000", tanggal=day(0), alasan="stok opname uji e2e")
s, body, _ = get("/stok/riwayat?bahan=" + b1); check("riwayat transaksi stok: pembelian & penyesuaian tercatat", "Pembelian" in body and "Penyesuaian" in body)
s, body, _ = get("/stok"); check("saldo stok & nilai persediaan tampil", "Nilai persediaan" in body)
if DB: check("saldo semua bahan konsisten dengan buku besar", sql("SELECT COUNT(*) FROM bahan b WHERE b.stok_saldo <> (SELECT COALESCE(SUM(qty),0) FROM transaksi_stok WHERE bahan_id=b.id)") == "0")

print("9. Pemakaian aktual & laporan")
tx0 = sql("SELECT COUNT(*) FROM transaksi_stok")
s, body, url = post(f"/produksi/{d5}/pemakaian", aktual_1="55500"); check("catat pemakaian (beras aktual 55.500 vs rencana 55.000)", s == 200 and "Pemakaian bahan dicatat" in body, f"{s} {url[-40:]}")
check("laporan: selisih beras +500 g, keterangan Lebih", "+500" in body and "Lebih" in body)
if DB:
    check("stok beras = 100.000 - 55.500", sql("SELECT stok_saldo FROM bahan WHERE kode='BHN-001'").startswith("44500"))
    check("status produksi SELESAI & pesanan DIPRODUKSI", sql(f"SELECT status FROM produksi WHERE tanggal_produksi='{d5}'") == "SELESAI" and sql(f"SELECT COUNT(*) FROM pesanan WHERE tanggal_produksi='{d5}' AND status<>'DIPRODUKSI'") == "0")
    tx1 = sql("SELECT COUNT(*) FROM transaksi_stok")
s, body, _ = post(f"/produksi/{d5}/pemakaian", aktual_1="1"); check("pemakaian kedua kali ditolak (tidak mengurangi stok dua kali)", "sudah dicatat" in body or "sudah" in body)
if DB: check("tidak ada transaksi tambahan setelah percobaan ganda", sql("SELECT COUNT(*) FROM transaksi_stok") == tx1)
s, body, _ = post(f"/produksi/{d5}/hitung"); check("produksi selesai tidak dapat dihitung ulang", "sudah selesai" in body)
pid_ = sql(f"SELECT MIN(id) FROM pesanan WHERE tanggal_produksi='{d5}'") or "1"
s, body, _ = post(f"/pesanan/{pid_}/ubah", **{**mk, "tgl_pesan": day(-20), "tgl_acara": d5, "tgl_produksi": d5, "menu_id": ["1", "", "", "", "", ""], "porsi": ["301", "", "", "", "", ""]})
check("pesanan yang sudah diproduksi tidak dapat diubah", "tidak dapat diubah" in body)
for path, text in [("/laporan/pemakaian", "Pemakaian"), ("/laporan/pembelian", "Total pembelian"), ("/laporan/harga", "Harga"), (f"/laporan/estimasi?pesanan={oid}", "Estimasi total biaya"), ("/laporan", "Estimasi Biaya")]:
    s, body, _ = get(path); check(f"laporan {path.split('?')[0]}", s == 200 and text in body)

print("10. HPP")
s, body, _ = get("/hpp?menu=1&dasar=rata"); check("HPP bahan baku Nasi Kotak A tampil", "HPP Bahan Baku" in body and "bukan HPP produksi lengkap" in body)
m = re.search(r"HPP Bahan Baku / Porsi</div><div class=\"stat-v\">Rp ([\d.]+)", body)
check("nilai HPP/porsi sesuai hitung manual (Rp 11.815)", m and m.group(1) == "11.815", str(m.group(1) if m else None))
check("rincian per komponen & per bahan tampil", "Rincian per Komponen" in body and "Rincian Bahan Baku per Porsi" in body)
s, body, url = post("/hpp/simpan", menu_id="1", dasar="RATA_RATA"); check("simpan snapshot HPP", "Snapshot HPP disimpan" in body and "/hpp/snapshot/" in url)
ayam = sql("SELECT id FROM bahan WHERE kode='BHN-011'") or "11"
snap_before = re.search(r"HPP / porsi</div><div class=\"stat-v\">Rp ([\d.]+)", body)
s, _, _ = post(f"/bahan/{ayam}/harga", harga="45000", tanggal=day(0))
s, body2, _ = get(url.replace(BASE, "")); snap_after = re.search(r"HPP / porsi</div><div class=\"stat-v\">Rp ([\d.]+)", body2)
check("snapshot lama tidak berubah setelah harga ayam naik", snap_before and snap_after and snap_before.group(1) == snap_after.group(1), f"{snap_before and snap_before.group(1)} vs {snap_after and snap_after.group(1)}")
s, body, _ = get("/hpp?menu=1&dasar=terakhir"); m2 = re.search(r"HPP Bahan Baku / Porsi</div><div class=\"stat-v\">Rp ([\d.]+)", body)
check("HPP dasar harga terakhir lebih tinggi setelah ayam naik", m2 and int(m2.group(1).replace(".", "")) > 11815, str(m2 and m2.group(1)))
s, body, _ = get("/hpp?menu=999"); check("menu tidak ada ditangani", s == 200 and "tidak ditemukan" in body)

print("11. Logout")
s, body, url = post("/logout"); check("logout -> halaman login", url.endswith("/login?info=logout") and "telah keluar" in body)
check("setelah logout dashboard dialihkan ke login", req(op, "GET", "/dashboard")[2].endswith("/login"))
print(f"\nHASIL: {ok} lulus, {bad} gagal"); sys.exit(1 if bad else 0)
