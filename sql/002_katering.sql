-- =====================================================================
-- Migration 002: seluruh tabel fitur katering (bahan, resep, pesanan, produksi, stok, HPP)
-- MySQL 8.x / MariaDB 10.5+. Jalankan SETELAH 001_auth_admin.sql:
--   mysql -u root -p < sql/002_katering.sql
-- Aman diulang (CREATE ... IF NOT EXISTS). Tidak ada data contoh di sini (lihat 003_data_contoh.sql).
-- Semua jumlah (stok, resep, kebutuhan) disimpan dalam SATUAN DASAR bahan (g, mL, pcs, butir).
-- =====================================================================
USE katering_dapur_ibu;

-- Satuan. faktor_dasar = banyaknya satuan dasar dimensi (g / mL / pcs) dalam 1 satuan ini.
CREATE TABLE IF NOT EXISTS units (
  kode         VARCHAR(10)  NOT NULL PRIMARY KEY,
  nama         VARCHAR(40)  NOT NULL,
  dimensi      ENUM('MASSA','VOLUME','JUMLAH') NOT NULL,
  faktor_dasar DECIMAL(18,6) NOT NULL,
  CONSTRAINT ck_units_faktor CHECK (faktor_dasar > 0)
) ENGINE=InnoDB;
INSERT IGNORE INTO units (kode, nama, dimensi, faktor_dasar) VALUES
 ('g','gram','MASSA',1), ('kg','kilogram','MASSA',1000), ('ons','ons','MASSA',100),
 ('mL','mililiter','VOLUME',1), ('L','liter','VOLUME',1000),
 ('sdm','sendok makan','VOLUME',15), ('sdt','sendok teh','VOLUME',5),
 ('pcs','buah','JUMLAH',1), ('butir','butir','JUMLAH',1), ('porsi','porsi','JUMLAH',1);

CREATE TABLE IF NOT EXISTS bahan (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  kode          VARCHAR(20)  NOT NULL,
  nama          VARCHAR(100) NOT NULL,
  kategori      VARCHAR(40)  NOT NULL,
  satuan_dasar  VARCHAR(10)  NOT NULL,
  satuan_beli   VARCHAR(30)  NOT NULL,
  isi_kemasan   DECIMAL(18,4) NOT NULL,
  densitas      DECIMAL(10,4) NULL,
  stok_saldo    DECIMAL(18,4) NOT NULL DEFAULT 0,
  harga_rata    DECIMAL(18,6) NOT NULL DEFAULT 0,
  stok_minimum  DECIMAL(18,4) NOT NULL DEFAULT 0,
  aktif         TINYINT(1)   NOT NULL DEFAULT 1,
  UNIQUE KEY uq_bahan_kode (kode),
  KEY ix_bahan_nama (nama),
  CONSTRAINT fk_bahan_satuan FOREIGN KEY (satuan_dasar) REFERENCES units(kode),
  CONSTRAINT ck_bahan_isi  CHECK (isi_kemasan > 0),
  CONSTRAINT ck_bahan_stok CHECK (stok_saldo >= 0),
  CONSTRAINT ck_bahan_dens CHECK (densitas IS NULL OR densitas > 0)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS komponen (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  kode          VARCHAR(20)  NOT NULL,
  nama          VARCHAR(100) NOT NULL,
  satuan_hasil  VARCHAR(10)  NOT NULL,
  yield_qty     DECIMAL(18,4) NOT NULL,
  versi         INT NOT NULL DEFAULT 1,
  aktif         TINYINT(1) NOT NULL DEFAULT 1,
  catatan       VARCHAR(255) NULL,
  UNIQUE KEY uq_komponen_kode (kode),
  CONSTRAINT fk_komponen_satuan FOREIGN KEY (satuan_hasil) REFERENCES units(kode),
  CONSTRAINT ck_komponen_yield CHECK (yield_qty > 0)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS komponen_item (
  id               INT AUTO_INCREMENT PRIMARY KEY,
  komponen_id      INT NOT NULL,
  bahan_id         INT NULL,
  sub_komponen_id  INT NULL,
  qty              DECIMAL(18,4) NOT NULL,
  satuan           VARCHAR(10) NOT NULL,
  UNIQUE KEY uq_ki_bahan (komponen_id, bahan_id),
  UNIQUE KEY uq_ki_sub   (komponen_id, sub_komponen_id),
  CONSTRAINT fk_ki_komponen FOREIGN KEY (komponen_id)     REFERENCES komponen(id) ON DELETE CASCADE,
  CONSTRAINT fk_ki_bahan    FOREIGN KEY (bahan_id)        REFERENCES bahan(id),
  CONSTRAINT fk_ki_sub      FOREIGN KEY (sub_komponen_id) REFERENCES komponen(id),
  CONSTRAINT fk_ki_satuan   FOREIGN KEY (satuan)          REFERENCES units(kode),
  CONSTRAINT ck_ki_qty CHECK (qty > 0),
  CONSTRAINT ck_ki_xor CHECK ((bahan_id IS NOT NULL AND sub_komponen_id IS NULL)
                           OR (bahan_id IS NULL AND sub_komponen_id IS NOT NULL))
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS menu (
  id             INT AUTO_INCREMENT PRIMARY KEY,
  kode           VARCHAR(20)  NOT NULL,
  nama           VARCHAR(100) NOT NULL,
  jenis_layanan  ENUM('NASI_KOTAK','PRASMANAN') NOT NULL,
  harga_jual     DECIMAL(18,2) NULL,
  versi          INT NOT NULL DEFAULT 1,
  aktif          TINYINT(1) NOT NULL DEFAULT 1,
  UNIQUE KEY uq_menu_kode (kode)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS menu_item (
  id           INT AUTO_INCREMENT PRIMARY KEY,
  menu_id      INT NOT NULL,
  komponen_id  INT NOT NULL,
  qty          DECIMAL(18,4) NOT NULL,
  satuan       VARCHAR(10) NOT NULL,
  UNIQUE KEY uq_mi (menu_id, komponen_id),
  CONSTRAINT fk_mi_menu     FOREIGN KEY (menu_id)     REFERENCES menu(id) ON DELETE CASCADE,
  CONSTRAINT fk_mi_komponen FOREIGN KEY (komponen_id) REFERENCES komponen(id),
  CONSTRAINT fk_mi_satuan   FOREIGN KEY (satuan)      REFERENCES units(kode),
  CONSTRAINT ck_mi_qty CHECK (qty > 0)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS resep_riwayat (
  id       INT AUTO_INCREMENT PRIMARY KEY,
  jenis    ENUM('MENU','KOMPONEN') NOT NULL,
  ref_id   INT NOT NULL,
  versi    INT NOT NULL,
  isi      TEXT NOT NULL,
  catatan  VARCHAR(255) NULL,
  user_id  INT UNSIGNED NULL,
  waktu    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY ix_rr_ref (jenis, ref_id, versi),
  CONSTRAINT fk_rr_user FOREIGN KEY (user_id) REFERENCES users(id)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS pelanggan (
  id       INT AUTO_INCREMENT PRIMARY KEY,
  nama     VARCHAR(100) NOT NULL,
  telepon  VARCHAR(30)  NULL,
  alamat   VARCHAR(255) NULL,
  tipe     ENUM('KANTOR','KELUARGA') NOT NULL DEFAULT 'KELUARGA'
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS pesanan (
  id               INT AUTO_INCREMENT PRIMARY KEY,
  no_pesanan       VARCHAR(30) NOT NULL,
  pelanggan_id     INT NOT NULL,
  tanggal_pesan    DATE NOT NULL,
  tanggal_acara    DATE NOT NULL,
  tanggal_produksi DATE NOT NULL,
  jenis_layanan    ENUM('NASI_KOTAK','PRASMANAN') NOT NULL,
  status           ENUM('DIKONFIRMASI','DIPRODUKSI','SELESAI','DIBATALKAN') NOT NULL DEFAULT 'DIKONFIRMASI',
  catatan          VARCHAR(255) NULL,
  dibuat_oleh      INT UNSIGNED NOT NULL,
  dibuat_pada      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  diubah_pada      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  UNIQUE KEY uq_pesanan_no (no_pesanan),
  KEY ix_pesanan_prod (tanggal_produksi, status),
  KEY ix_pesanan_acara (tanggal_acara),
  CONSTRAINT fk_pesanan_pelanggan FOREIGN KEY (pelanggan_id) REFERENCES pelanggan(id),
  CONSTRAINT fk_pesanan_user      FOREIGN KEY (dibuat_oleh)  REFERENCES users(id),
  CONSTRAINT ck_pesanan_tgl1 CHECK (tanggal_acara >= tanggal_pesan),
  CONSTRAINT ck_pesanan_tgl2 CHECK (tanggal_produksi <= tanggal_acara)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS pesanan_item (
  id          INT AUTO_INCREMENT PRIMARY KEY,
  pesanan_id  INT NOT NULL,
  menu_id     INT NOT NULL,
  porsi       INT NOT NULL,
  UNIQUE KEY uq_pi (pesanan_id, menu_id),
  CONSTRAINT fk_pi_pesanan FOREIGN KEY (pesanan_id) REFERENCES pesanan(id) ON DELETE CASCADE,
  CONSTRAINT fk_pi_menu    FOREIGN KEY (menu_id)    REFERENCES menu(id),
  CONSTRAINT ck_pi_porsi CHECK (porsi > 0)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS pesanan_riwayat (
  id                INT AUTO_INCREMENT PRIMARY KEY,
  pesanan_id        INT NOT NULL,
  waktu             DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  user_id           INT UNSIGNED NOT NULL,
  aksi              ENUM('BUAT','UBAH','BATAL','STATUS') NOT NULL,
  nilai_lama        TEXT NULL,
  nilai_baru        TEXT NULL,
  alasan            VARCHAR(255) NULL,
  otorisasi_khusus  TINYINT(1) NOT NULL DEFAULT 0,
  KEY ix_pr_pesanan (pesanan_id),
  CONSTRAINT fk_pr_pesanan FOREIGN KEY (pesanan_id) REFERENCES pesanan(id),
  CONSTRAINT fk_pr_user    FOREIGN KEY (user_id)    REFERENCES users(id)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS produksi (
  id                INT AUTO_INCREMENT PRIMARY KEY,
  tanggal_produksi  DATE NOT NULL,
  status            ENUM('RENCANA','SELESAI') NOT NULL DEFAULT 'RENCANA',
  dihitung_pada     DATETIME NULL,
  dihitung_oleh     INT UNSIGNED NULL,
  versi_resep       TEXT NULL,
  selesai_pada      DATETIME NULL,
  selesai_oleh      INT UNSIGNED NULL,
  UNIQUE KEY uq_produksi_tgl (tanggal_produksi),
  CONSTRAINT fk_produksi_hitung  FOREIGN KEY (dihitung_oleh) REFERENCES users(id),
  CONSTRAINT fk_produksi_selesai FOREIGN KEY (selesai_oleh)  REFERENCES users(id)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS pembelian (
  id            INT AUTO_INCREMENT PRIMARY KEY,
  no_pembelian  VARCHAR(30) NOT NULL,
  tanggal       DATE NOT NULL,
  pemasok       VARCHAR(100) NULL,
  produksi_id   INT NULL,
  catatan       VARCHAR(255) NULL,
  dibuat_oleh   INT UNSIGNED NOT NULL,
  dibuat_pada   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY uq_pembelian_no (no_pembelian),
  KEY ix_pembelian_tgl (tanggal),
  CONSTRAINT fk_pembelian_produksi FOREIGN KEY (produksi_id) REFERENCES produksi(id),
  CONSTRAINT fk_pembelian_user     FOREIGN KEY (dibuat_oleh) REFERENCES users(id)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS pembelian_item (
  id             INT AUTO_INCREMENT PRIMARY KEY,
  pembelian_id   INT NOT NULL,
  bahan_id       INT NOT NULL,
  jml_kemasan    DECIMAL(12,3) NOT NULL,
  harga_kemasan  DECIMAL(18,2) NOT NULL,
  CONSTRAINT fk_pbi_pembelian FOREIGN KEY (pembelian_id) REFERENCES pembelian(id) ON DELETE CASCADE,
  CONSTRAINT fk_pbi_bahan     FOREIGN KEY (bahan_id)     REFERENCES bahan(id),
  CONSTRAINT ck_pbi_jml   CHECK (jml_kemasan > 0),
  CONSTRAINT ck_pbi_harga CHECK (harga_kemasan >= 0)
) ENGINE=InnoDB;

-- Riwayat harga: hanya INSERT, tidak pernah UPDATE/DELETE.
CREATE TABLE IF NOT EXISTS bahan_riwayat_harga (
  id                INT AUTO_INCREMENT PRIMARY KEY,
  bahan_id          INT NOT NULL,
  tanggal_berlaku   DATE NOT NULL,
  harga_kemasan     DECIMAL(18,2) NOT NULL,
  sumber            ENUM('AWAL','MANUAL','PEMBELIAN') NOT NULL,
  pembelian_id      INT NULL,
  dibuat_oleh       INT UNSIGNED NULL,
  dibuat_pada       DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY ix_rh_bahan (bahan_id, tanggal_berlaku, id),
  CONSTRAINT fk_rh_bahan     FOREIGN KEY (bahan_id)     REFERENCES bahan(id),
  CONSTRAINT fk_rh_pembelian FOREIGN KEY (pembelian_id) REFERENCES pembelian(id),
  CONSTRAINT fk_rh_user      FOREIGN KEY (dibuat_oleh)  REFERENCES users(id),
  CONSTRAINT ck_rh_harga CHECK (harga_kemasan >= 0)
) ENGINE=InnoDB;

CREATE OR REPLACE VIEW v_harga_terakhir AS
SELECT h.bahan_id, h.harga_kemasan, h.tanggal_berlaku
FROM bahan_riwayat_harga h
WHERE NOT EXISTS (
  SELECT 1 FROM bahan_riwayat_harga x
  WHERE x.bahan_id = h.bahan_id
    AND (x.tanggal_berlaku > h.tanggal_berlaku
         OR (x.tanggal_berlaku = h.tanggal_berlaku AND x.id > h.id)));

-- Hasil perhitungan kebutuhan + reservasi per tanggal produksi. Hitung ulang = MENGGANTI semua baris.
-- qty_reservasi adalah reservasi stok: TIDAK mengubah bahan.stok_saldo.
CREATE TABLE IF NOT EXISTS produksi_kebutuhan (
  produksi_id           INT NOT NULL,
  bahan_id              INT NOT NULL,
  kebutuhan_kotor       DECIMAL(18,4) NOT NULL,
  stok_fisik            DECIMAL(18,4) NOT NULL,
  stok_dicadangkan_lain DECIMAL(18,4) NOT NULL,
  stok_tersedia         DECIMAL(18,4) NOT NULL,
  qty_reservasi         DECIMAL(18,4) NOT NULL,
  kebutuhan_bersih      DECIMAL(18,4) NOT NULL,
  jml_kemasan           INT NOT NULL,
  harga_kemasan         DECIMAL(18,2) NOT NULL,
  biaya_est             DECIMAL(18,2) NOT NULL,
  PRIMARY KEY (produksi_id, bahan_id),
  CONSTRAINT fk_pk_produksi FOREIGN KEY (produksi_id) REFERENCES produksi(id) ON DELETE CASCADE,
  CONSTRAINT fk_pk_bahan    FOREIGN KEY (bahan_id)    REFERENCES bahan(id),
  CONSTRAINT ck_pk_nonneg CHECK (kebutuhan_bersih >= 0 AND jml_kemasan >= 0 AND qty_reservasi >= 0)
) ENGINE=InnoDB;

-- Buku besar stok: hanya INSERT (koreksi lewat transaksi PENYESUAIAN).
CREATE TABLE IF NOT EXISTS transaksi_stok (
  id            BIGINT AUTO_INCREMENT PRIMARY KEY,
  bahan_id      INT NOT NULL,
  tanggal       DATE NOT NULL,
  jenis         ENUM('SALDO_AWAL','PEMBELIAN','PEMAKAIAN','PENYESUAIAN') NOT NULL,
  qty           DECIMAL(18,4) NOT NULL,
  harga_satuan  DECIMAL(18,6) NOT NULL,
  saldo_setelah DECIMAL(18,4) NOT NULL,
  ref_tipe      ENUM('PEMBELIAN','PRODUKSI','MANUAL') NOT NULL,
  ref_id        INT NULL,
  alasan        VARCHAR(255) NULL,
  dibuat_oleh   INT UNSIGNED NULL,
  dibuat_pada   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY ix_ts_bahan (bahan_id, tanggal, id),
  KEY ix_ts_ref (ref_tipe, ref_id),
  CONSTRAINT fk_ts_bahan FOREIGN KEY (bahan_id)    REFERENCES bahan(id),
  CONSTRAINT fk_ts_user  FOREIGN KEY (dibuat_oleh) REFERENCES users(id),
  CONSTRAINT ck_ts_saldo CHECK (saldo_setelah >= 0)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS produksi_pemakaian (
  id                 INT AUTO_INCREMENT PRIMARY KEY,
  produksi_id        INT NOT NULL,
  bahan_id           INT NOT NULL,
  qty_rencana        DECIMAL(18,4) NOT NULL,
  qty_aktual         DECIMAL(18,4) NOT NULL,
  transaksi_stok_id  BIGINT NULL,
  UNIQUE KEY uq_pp (produksi_id, bahan_id),
  CONSTRAINT fk_pp_produksi FOREIGN KEY (produksi_id)       REFERENCES produksi(id),
  CONSTRAINT fk_pp_bahan    FOREIGN KEY (bahan_id)          REFERENCES bahan(id),
  CONSTRAINT fk_pp_ts       FOREIGN KEY (transaksi_stok_id) REFERENCES transaksi_stok(id),
  CONSTRAINT ck_pp_qty CHECK (qty_aktual >= 0 AND qty_rencana >= 0)
) ENGINE=InnoDB;

-- HPP: snapshot tidak pernah diubah (cakupan: biaya BAHAN BAKU saja).
CREATE TABLE IF NOT EXISTS hpp_snapshot (
  id             INT AUTO_INCREMENT PRIMARY KEY,
  menu_id        INT NOT NULL,
  dihitung_pada  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  dasar_harga    ENUM('RATA_RATA','TERAKHIR') NOT NULL,
  cakupan        VARCHAR(30) NOT NULL DEFAULT 'BAHAN_BAKU',
  hpp_per_porsi  DECIMAL(18,4) NOT NULL,
  versi_menu     INT NOT NULL,
  rincian_versi  TEXT NULL,
  dibuat_oleh    INT UNSIGNED NULL,
  KEY ix_hs_menu (menu_id, dihitung_pada),
  CONSTRAINT fk_hs_menu FOREIGN KEY (menu_id)     REFERENCES menu(id),
  CONSTRAINT fk_hs_user FOREIGN KEY (dibuat_oleh) REFERENCES users(id)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS hpp_detail (
  id               INT AUTO_INCREMENT PRIMARY KEY,
  snapshot_id      INT NOT NULL,
  jenis            ENUM('KOMPONEN','BAHAN') NOT NULL,
  komponen_id      INT NULL,
  bahan_id         INT NULL,
  qty_per_porsi    DECIMAL(18,6) NOT NULL,
  satuan           VARCHAR(10) NOT NULL,
  harga_satuan     DECIMAL(18,6) NULL,
  biaya_per_porsi  DECIMAL(18,6) NOT NULL,
  CONSTRAINT fk_hd_snapshot FOREIGN KEY (snapshot_id) REFERENCES hpp_snapshot(id) ON DELETE CASCADE,
  CONSTRAINT fk_hd_komponen FOREIGN KEY (komponen_id) REFERENCES komponen(id),
  CONSTRAINT fk_hd_bahan    FOREIGN KEY (bahan_id)    REFERENCES bahan(id)
) ENGINE=InnoDB;
