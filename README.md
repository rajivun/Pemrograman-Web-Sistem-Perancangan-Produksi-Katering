# Sistem Perencanaan Produksi Katering Dapur Ibu (Go + MySQL/MariaDB)

Aplikasi web untuk merencanakan produksi katering: menghitung kebutuhan bahan dari resep bertingkat dan pesanan,
menyusun daftar belanja, mengelola stok, dan menghitung HPP bahan baku. Satu jenis pengguna: **Admin**.

## Fitur
| Menu | Isi |
|---|---|
| Dashboard | ringkasan pesanan aktif, porsi, bahan perlu dibeli, nilai persediaan, grafik, stok menipis |
| Bahan Baku | CRUD bahan, satuan dasar/beli, konversi satuan (densitas untuk g↔mL), riwayat harga, nonaktifkan |
| Menu & Resep | menu, komponen (bahan olahan), resep bertingkat, pohon resep, pencegahan siklus, riwayat versi resep |
| Pesanan | pesanan + banyak menu, batas ubah **H-2**, otorisasi khusus (alasan wajib), riwayat perubahan, estimasi biaya |
| Perencanaan Produksi | hitung kebutuhan per tanggal produksi, catat pemakaian aktual (produksi selesai) |
| Kebutuhan Bahan | kebutuhan kotor → stok tersedia → kebutuhan bersih → kemasan (dibulatkan ke atas) → daftar belanja |
| Pembelian & Persediaan | pembelian (menambah stok + riwayat harga), saldo stok, riwayat transaksi, penyesuaian stok |
| Perhitungan HPP | HPP **bahan baku** per porsi (per komponen & per bahan), snapshot yang tidak berubah |
| Laporan | kebutuhan, belanja, pemakaian aktual vs rencana, pembelian, riwayat harga, stok, HPP, estimasi pesanan |

## Prasyarat
Go 1.22+ dan MySQL 8 / MariaDB 10.5+.

## Instalasi
1. **Database** (urut): `mysql -u root -p < sql/001_auth_admin.sql` lalu `< sql/002_katering.sql`
2. **User database aplikasi** (jangan pakai root):
   ```sql
   CREATE USER 'dapur'@'localhost' IDENTIFIED BY 'GANTI_PASSWORD_KUAT';
   GRANT SELECT, INSERT, UPDATE, DELETE ON katering_dapur_ibu.* TO 'dapur'@'localhost';
   ```
3. **Konfigurasi**: `cp .env.example .env` dan isi `DB_USER`, `DB_PASS`, dst.
4. **Dependensi**: `go mod tidy` (go.mod memakai `replace golang.org/x/crypto => github.com/golang/crypto`; hapus baris itu bila akses golang.org normal).
5. **Admin pertama** (tidak ada registrasi publik):
   `go run ./cmd/createadmin -nama "Ibu Admin" -username admin -email admin@dapuribu.id`
   (password diminta di terminal, atau lewat variabel `ADMIN_PASSWORD`; lupa password: tambahkan `-reset`).
6. **Data contoh** (opsional, untuk demo/uji; jalankan sekali): `mysql -u root -p katering_dapur_ibu < sql/003_data_contoh.sql`
7. **Jalankan**: `go run .` lalu buka http://localhost:8080 dan login dengan email + password Admin.

Data contoh berisi 16 bahan, 8 komponen (resep bertingkat: Bumbu Dasar Kuning dipakai Nasi Kuning & Ayam Goreng), 3 menu, dan 5 pesanan
dengan tanggal relatif terhadap hari impor. Untuk mengulang dari awal: hapus database lalu ulangi langkah 1–6.

## Struktur proyek
```
main.go                       titik masuk
config/ database/             konfigurasi .env, koneksi MySQL
models/user.go                akses data users
services/                     LOGIKA BISNIS
  auth.go password.go limiter.go   login, session, bcrypt, batas percobaan
  dec.go units.go recipe.go        desimal eksak (big.Rat), konversi satuan, graf resep & ledakan resep
  planner.go                       kebutuhan, stok tersedia/reservasi, daftar belanja
  stock.go                         pembelian, pemakaian, penyesuaian, buku besar stok
  orders.go                        pesanan, batas H-2, riwayat
  master.go views.go hpp.go        bahan/satuan/resep/menu, query tampilan & laporan, HPP
handlers/                     HTTP: rute, middleware (requireAuth + CSRF), handler per modul
templates/                    HTML (layout.html + satu file per halaman)
static/                       css, js, bootstrap lokal
sql/                          001 auth, 002 tabel katering, 003 data contoh
cmd/createadmin/              perintah buat/reset Admin
tests/                        e2e_login.sh, e2e_app.py
docs/laporan-perancangan.md   analisis, diagram, ERD, algoritma, pengujian
```
Menambah fitur: query di `services/`, handler di `handlers/`, daftarkan rute di `Routes()` (`handlers/handlers.go`), template di `templates/`.

## Aturan bisnis penting (diterapkan di kode)
- Semua jumlah disimpan dalam **satuan dasar** (g, mL, pcs, butir); konversi hanya antar satuan sejenis, g↔mL hanya jika bahan punya densitas.
- **Perencanaan ≠ pemakaian**: menghitung kebutuhan hanya menulis `produksi_kebutuhan` (kebutuhan + reservasi). Stok fisik hanya berkurang saat **pemakaian aktual dicatat**, sekali per tanggal produksi.
- Hitung ulang bersifat **idempoten** (mengganti hasil lama); perubahan pesanan memicu hitung ulang otomatis tanpa transaksi stok.
- Stok tersedia = stok fisik − reservasi tanggal produksi **lebih awal** yang belum selesai (tidak terhitung dua kali). Kekurangan = MAKS(0, …); kemasan = pembulatan ke atas.
- Resep bertingkat diuraikan **sekali per komponen dengan total kebutuhannya** (urutan topologis) → komponen bersama tidak terhitung ganda.
- Pesanan dapat diubah/dibatalkan sampai **H-2** (tepat H-2 boleh; H-1 dan hari-H ditolak). Setelah itu hanya dengan otorisasi khusus + alasan yang tercatat di riwayat.
- Riwayat harga, buku besar stok, snapshot HPP, dan riwayat versi resep hanya **ditambah**, tidak diubah/dihapus. Harga rata-rata tertimbang diperbarui saat pembelian.
- **HPP = biaya bahan baku saja** (tanpa tenaga kerja, gas, overhead).

## Pengujian
- Logika bisnis (database sungguhan, dibuat ulang tiap run): `go test ./...`
  Perlu klien `mysql`/`mariadb` dan user database `dapur`; atur lewat `TEST_MYSQL_CLI` (default `mariadb -uroot`),
  `TEST_DB_USER`, `TEST_DB_PASS`. Database uji bernama `katering_test`; bila tidak tersedia, tes dilewati.
- Alur web (server harus berjalan; menulis data uji ke database demo):
  `DB_CHECK="mysql -u root -p... katering_dapur_ibu -N -e" python3 tests/e2e_app.py`
  dan `bash tests/e2e_login.sh` (autentikasi). Variabel `BASE`, `EMAIL`, `PASS` dapat diatur.

## Keamanan
bcrypt (cost 12); session sisi server (hanya hash token disimpan), token diganti saat login; cookie HttpOnly + SameSite=Lax (+ Secure bila `COOKIE_SECURE=true`);
CSRF pada semua POST; pembatasan percobaan login; query berparameter; `html/template` (auto-escape); CSP tanpa skrip/gaya inline; header `no-store` pada halaman dinamis.
Untuk produksi gunakan HTTPS dan `COOKIE_SECURE=true`.

## Keterbatasan yang diketahui
- Hanya satu peran (Admin). Otorisasi khusus H-2 dilakukan Admin sendiri (alasan wajib dan tercatat), tidak oleh peran terpisah.
- Tidak ada pembelian terencana yang dihitung sebagai stok tersedia sebelum diterima (disengaja).
- Reservasi dihitung per tanggal produksi (satu rencana per tanggal); tidak ada alokasi per pesanan.
- Pembelian tidak dapat diedit/dibatalkan (koreksi lewat penyesuaian stok). Pesanan tidak dapat dihapus, hanya dibatalkan.
- Pembatasan login disimpan di memori proses (reset saat server restart); IP diambil dari koneksi langsung (di belakang proxy akan terlihat IP proxy).
- Tampilan dibuat dengan Bootstrap + CSS sendiri dan diuji lewat HTTP/HTML; belum diuji visual di berbagai browser.
