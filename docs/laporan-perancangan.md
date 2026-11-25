# Laporan Perancangan — Sistem Perencanaan Produksi Katering Dapur Ibu

## 1. Permasalahan dan solusi
Kebutuhan bahan diperkirakan dari pengalaman sehingga sering kurang atau berlebih. Penyebab: resep bertingkat sulit dihitung manual, satuan resep
(g, mL) berbeda dari satuan beli (karung, pouch), resep berbasis jumlah tertentu (mis. 20 porsi), stok tidak tercatat terstruktur, dan harga berubah tanpa riwayat.
Solusi: perhitungan otomatis dari menu → komponen → bahan, perbandingan dengan stok, daftar belanja dalam kemasan, buku besar stok, riwayat harga, dan HPP bahan baku yang transparan.

## 2. Kebutuhan
**Fungsional:** autentikasi Admin; CRUD bahan/satuan/harga; menu, komponen, resep bertingkat; pesanan + batas H-2; perhitungan kebutuhan & daftar belanja;
pembelian, pemakaian, penyesuaian, saldo & riwayat stok; HPP; laporan; dashboard.
**Nonfungsional:** akurasi (pecahan eksak `big.Rat`, kolom `DECIMAL`), integritas (FK, CHECK, transaksi), keterlacakan (riwayat tak berubah), idempotensi hitung ulang, keamanan (bcrypt, CSRF, session sisi server).
**Aktor:** Admin (login, logout, kelola data, periksa stok, lihat rencana/kebutuhan, catat pembelian & pemakaian, perbarui status produksi, ringkasan pesanan, HPP, laporan).

## 3. Aturan bisnis
| ID | Aturan |
|---|---|
| BR-01 | Satuan dasar bahan: g, mL, pcs, butir; satuan beli dengan isi kemasan dalam satuan dasar. |
| BR-02 | Stok, resep, dan transaksi disimpan dalam satuan dasar. |
| BR-03 | Konversi hanya antar satuan sejenis; g↔mL hanya dengan densitas bahan. |
| BR-04 | Bahan yang sudah dipakai tidak dihapus, hanya dinonaktifkan. |
| BR-05 | Perubahan harga selalu menambah baris riwayat; baris lama tidak diubah. |
| BR-06 | Nilai persediaan memakai rata-rata tertimbang bergerak (diperbarui saat pembelian). |
| BR-07/08 | Resep punya basis hasil; tiap baris resep berisi tepat satu: bahan atau komponen. |
| BR-09 | Graf resep harus DAG; siklus ditolak. |
| BR-10 | Perubahan resep menaikkan versi dan dicatat di `resep_riwayat`; perhitungan menyimpan versi yang dipakai. |
| BR-11 | Pesanan punya tanggal pesan, acara, dan produksi (default = acara). |
| BR-12 | Perubahan pesanan boleh jika hari ini ≤ tanggal acara − 2 hari (hari kalender). Tepat H-2 boleh; H-1 dan hari-H ditolak. |
| BR-13 | Setelah batas, perubahan hanya dengan otorisasi khusus + alasan (dilakukan Admin pada tahap satu peran ini). |
| BR-14 | Setiap perubahan pesanan tercatat (nilai lama/baru, pengguna, waktu, alasan). |
| BR-15 | Pesanan dibatalkan tidak ikut perhitungan. |
| BR-16/17 | Kebutuhan (rencana) ≠ reservasi ≠ pemakaian; pesanan tidak langsung mengurangi stok. |
| BR-18 | Hitung ulang mengganti hasil lama (idempoten). |
| BR-19/20 | Transaksi stok tidak diubah/dihapus; stok tidak boleh negatif. |
| BR-21 | Bersih = MAKS(0, kotor − tersedia); kemasan = CEIL(bersih ÷ isi). |
| BR-22 | Tersedia = stok fisik − reservasi tanggal produksi lebih awal yang belum selesai. |
| BR-23/24 | HPP = biaya bahan baku saja; disimpan sebagai snapshot yang tidak berubah. |

## 4. Use case (PlantUML)
```plantuml
@startuml
left to right direction
actor Admin
rectangle "Sistem Perencanaan Produksi Katering" {
  usecase "Login / Logout" as U1
  usecase "Kelola bahan, satuan, harga" as U2
  usecase "Kelola menu, komponen, resep" as U3
  usecase "Catat & ubah pesanan (maks. H-2)" as U4
  usecase "Hitung kebutuhan bahan" as U5
  usecase "Lihat daftar belanja" as U6
  usecase "Catat pembelian" as U7
  usecase "Catat pemakaian / selesaikan produksi" as U8
  usecase "Penyesuaian stok" as U9
  usecase "Hitung HPP bahan baku" as U10
  usecase "Lihat laporan & dashboard" as U11
}
Admin --> U1 : "(semua fungsi mensyaratkan login)"
Admin --> U2
Admin --> U3
Admin --> U4
Admin --> U5
Admin --> U7
Admin --> U8
Admin --> U9
Admin --> U10
Admin --> U11
U5 ..> U6 : <<include>>
U7 ..> U6 : <<extend>>
@enduml
```

## 5. Activity diagram (PlantUML)
**Pencatatan / perubahan pesanan**
```plantuml
@startuml
start
:Isi pesanan (pelanggan, tanggal, menu & porsi);
if (Pesanan baru?) then (ya)
  :Simpan pesanan + riwayat BUAT;
else (ubah/batal)
  if (hari ini <= tanggal acara - 2 hari?) then (ya)
    :Simpan perubahan + riwayat UBAH;
  else (tidak)
    if (otorisasi khusus + alasan?) then (ya)
      :Simpan, tandai otorisasi khusus;
    else (tidak)
      :Tolak perubahan;
      stop
    endif
  endif
endif
:Hitung ulang rencana tanggal terkait (tanpa transaksi stok);
stop
@enduml
```
**Perhitungan kebutuhan dan daftar belanja**
```plantuml
@startuml
start
:Ambil pesanan DIKONFIRMASI pada tanggal produksi;
:Jumlahkan porsi per menu;
:Menu -> kebutuhan komponen (dijumlahkan per komponen);
:Urutkan komponen topologis (induk sebelum anak);
repeat
  :Proses 1 komponen dengan total kebutuhannya\n(faktor = kebutuhan / basis resep);
  :Tambahkan ke bahan baku atau sub-komponen;
repeat while (masih ada komponen?)
:Tersedia = stok fisik - reservasi tanggal lebih awal;
:Bersih = MAKS(0, kotor - tersedia);
:Kemasan = CEIL(bersih / isi kemasan);
:Ganti hasil lama (kebutuhan + reservasi);
stop
@enduml
```
**Pembelian dan pemakaian stok**
```plantuml
@startuml
start
fork
  :Catat pembelian (jumlah kemasan, harga);
  :Stok += kemasan x isi; harga rata-rata diperbarui;
  :Tambah riwayat harga bila harga berubah;
fork again
  :Isi pemakaian aktual per bahan;
  if (rencana sudah dihitung & belum selesai?) then (ya)
    if (aktual <= saldo semua bahan?) then (ya)
      :Kurangi stok, catat transaksi PEMAKAIAN;
      :Produksi SELESAI; pesanan DIPRODUKSI;
    else (tidak)
      :Tolak seluruhnya (rollback);
    endif
  else (tidak)
    :Tolak;
  endif
end fork
:Hitung ulang rencana yang belum selesai;
stop
@enduml
```

## 6. ERD (Mermaid)
```mermaid
erDiagram
  users ||--o{ sessions : memiliki
  units ||--o{ bahan : "satuan dasar"
  units ||--o{ komponen : "satuan hasil"
  bahan ||--o{ bahan_riwayat_harga : "riwayat harga"
  bahan ||--o{ komponen_item : dipakai
  komponen ||--o{ komponen_item : "terdiri atas"
  komponen ||--o{ komponen_item : "sub-komponen"
  komponen ||--o{ menu_item : dipakai
  menu ||--o{ menu_item : "terdiri atas"
  pelanggan ||--o{ pesanan : memesan
  pesanan ||--o{ pesanan_item : memuat
  menu ||--o{ pesanan_item : dipesan
  pesanan ||--o{ pesanan_riwayat : riwayat
  produksi ||--o{ produksi_kebutuhan : "kebutuhan & reservasi"
  bahan ||--o{ produksi_kebutuhan : dibutuhkan
  produksi |o--o{ pembelian : "ref daftar belanja"
  pembelian ||--o{ pembelian_item : memuat
  bahan ||--o{ pembelian_item : dibeli
  bahan ||--o{ transaksi_stok : "buku besar"
  produksi ||--o{ produksi_pemakaian : "pemakaian aktual"
  bahan ||--o{ produksi_pemakaian : terpakai
  transaksi_stok |o--o| produksi_pemakaian : mencatat
  menu ||--o{ hpp_snapshot : "HPP tersimpan"
  hpp_snapshot ||--o{ hpp_detail : rincian
```
Tabel `resep_riwayat` menyimpan salinan versi resep (acuan logis ke `menu`/`komponen` lewat `jenis` + `ref_id`).

## 7. Struktur database (ringkas)
| Tabel | Fungsi / kolom kunci |
|---|---|
| `users`, `sessions` | akun Admin (password bcrypt), session sisi server (hash token, CSRF, kedaluwarsa) |
| `units` | satuan: `kode` (PK), `dimensi`, `faktor_dasar` |
| `bahan` | `kode` unik, `satuan_dasar` (FK), `satuan_beli`, `isi_kemasan`, `densitas`, `stok_saldo`, `harga_rata`, `stok_minimum` |
| `bahan_riwayat_harga` | harga per kemasan + `tanggal_berlaku`, `sumber` (hanya INSERT); view `v_harga_terakhir` |
| `komponen`, `komponen_item` | bahan olahan + resep; item mengacu **bahan XOR sub-komponen** (CHECK) |
| `menu`, `menu_item` | menu dan komponennya per 1 porsi; `resep_riwayat` untuk versi |
| `pelanggan`, `pesanan`, `pesanan_item`, `pesanan_riwayat` | pesanan (tanggal pesan/acara/produksi), detail menu & porsi, riwayat perubahan |
| `produksi`, `produksi_kebutuhan` | satu baris per tanggal produksi; hasil kebutuhan + reservasi per bahan |
| `pembelian`, `pembelian_item` | penerimaan bahan |
| `transaksi_stok` | buku besar (kuantitas bertanda, saldo setelah, referensi); hanya INSERT |
| `produksi_pemakaian` | rencana vs aktual per bahan, tertaut ke transaksi stok |
| `hpp_snapshot`, `hpp_detail` | HPP tersimpan (dasar harga, versi) + rincian per komponen/bahan |

Integritas: FK di semua relasi, CHECK (jumlah > 0, stok ≥ 0, XOR resep, tanggal), indeks pada kolom pencarian, dan transaksi database (dengan `SELECT … FOR UPDATE` pada baris bahan) untuk pembelian, pemakaian, dan penyesuaian.

## 8. Algoritma inti
1. **Resep bertingkat:** `MenuToKompNeed` mengubah porsi menu menjadi kebutuhan komponen tingkat pertama (dijumlahkan per komponen). `ExplodeKomp` mengurutkan komponen secara topologis (DFS postorder dibalik), lalu memproses setiap komponen **satu kali**: faktor = kebutuhan ÷ basis resep; tiap baris resep menambah kebutuhan bahan (setelah konversi satuan) atau kebutuhan sub-komponen. Karena induk diproses sebelum anak, komponen bersama (Bumbu Dasar Kuning) terhitung tepat sekali dengan total kebutuhannya.
2. **Siklus:** sebelum menyimpan baris resep, `WouldCreateCycle(induk, sub)` memeriksa apakah induk dapat dicapai dari sub.
3. **Kebutuhan & belanja:** lihat activity diagram. Semua aritmetika memakai pecahan eksak; pembulatan hanya pada `CEIL` kemasan.
4. **Stok:** pembelian: `avg_baru = (saldo × avg + qty × harga_satuan) ÷ saldo_baru`. Pemakaian: hanya saat produksi `RENCANA → SELESAI` (satu kali), ditolak seluruhnya bila ada bahan melebihi saldo.
5. **HPP:** HPP per porsi = Σ (kebutuhan bahan per 1 porsi menu × harga per satuan dasar). Dasar harga: rata-rata tertimbang (default) atau pembelian terakhir. Rincian per komponen dan per bahan berjumlah sama. Snapshot menyimpan harga dan versi resep.

## 9. Pengujian (hasil aktual)
| Kelompok | Cakupan | Hasil |
|---|---|---|
| `go test ./...` (database nyata) | Kasus 1–8 tugas, reservasi lintas tanggal, siklus resep, penyesuaian & penghapusan, bcrypt, limiter | lulus |
| Uji mutasi | pembulatan kemasan, kekurangan negatif, cadangan stok sengaja dirusak | tes mendeteksi ketiganya |
| `tests/e2e_app.py` (HTTP) | CRUD bahan, satuan, resep & siklus, pesanan & H-1/H-2/hari-H, kebutuhan (beras 55.000 g → 10 karung), pembelian, pemakaian ganda, HPP & snapshot, logout | 98 lulus, 0 gagal (instalasi bersih) |
| `tests/e2e_login.sh` | login/logout, CSRF, regenerasi session, brute force, kedaluwarsa | 55 lulus, 0 gagal |

Contoh perhitungan terverifikasi: Nasi Kotak A × 100 → beras 10.000 g, ayam 15.000 g, minyak 8.060 mL; stok 7.000 g dan kebutuhan 18.000 g → kekurangan 11.000 g → 3 karung (15 kg); HPP bahan baku Nasi Kotak A ≈ Rp 11.815 per porsi.

## 10. Keterbatasan
Satu peran; otorisasi khusus H-2 oleh Admin sendiri; HPP hanya bahan baku; reservasi per tanggal (bukan per pesanan); pembelian tidak dapat diedit (koreksi lewat penyesuaian); tampilan belum diuji di banyak browser.
