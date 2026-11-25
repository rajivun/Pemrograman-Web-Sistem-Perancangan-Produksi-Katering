-- =====================================================================
-- Data contoh (demo). Jalankan SEKALI pada database yang masih kosong, SETELAH 001 dan 002 dan
-- setelah akun Admin dibuat (go run ./cmd/createadmin). Tanggal pesanan relatif terhadap CURDATE().
--   mysql -u root -p < sql/003_data_contoh.sql
-- =====================================================================
USE katering_dapur_ibu;
SET @uid = (SELECT MIN(id) FROM users);

INSERT INTO bahan (kode, nama, kategori, satuan_dasar, satuan_beli, isi_kemasan, densitas, stok_minimum) VALUES
 ('BHN-001','Beras',               'Bahan Pokok',   'g',    'karung', 5000, NULL, 5000),
 ('BHN-002','Minyak Goreng',       'Minyak',        'mL',   'pouch',  2000, 0.9200, 2000),
 ('BHN-003','Bawang Merah',        'Bumbu',         'g',    'kg',     1000, NULL, 1000),
 ('BHN-004','Bawang Putih',        'Bumbu',         'g',    'kg',     1000, NULL, 1000),
 ('BHN-005','Kunyit',              'Bumbu',         'g',    'kg',     1000, NULL, 500),
 ('BHN-006','Lengkuas',            'Bumbu',         'g',    'kg',     1000, NULL, 500),
 ('BHN-007','Serai',               'Bumbu',         'g',    'ikat',   250,  NULL, 250),
 ('BHN-008','Garam',               'Bumbu',         'g',    'bungkus',500,  NULL, 500),
 ('BHN-009','Gula Pasir',          'Bumbu',         'g',    'kg',     1000, NULL, 1000),
 ('BHN-010','Santan Instan',       'Bahan Basah',   'mL',   'kotak',  1000, NULL, 1000),
 ('BHN-011','Ayam Potong',         'Protein',       'g',    'kg',     1000, NULL, 3000),
 ('BHN-012','Telur Ayam',          'Protein',       'butir','tray',   30,   NULL, 30),
 ('BHN-013','Cabai Merah Keriting','Sayur & Cabai', 'g',    'kg',     1000, NULL, 500),
 ('BHN-014','Tomat',               'Sayur & Cabai', 'g',    'kg',     1000, NULL, 500),
 ('BHN-015','Terasi',              'Bumbu',         'g',    'bungkus',100,  NULL, 100),
 ('BHN-016','Kotak Nasi',          'Kemasan',       'pcs',  'pak',    100,  NULL, 100);

CREATE TEMPORARY TABLE seed_bahan (kode VARCHAR(20), harga DECIMAL(18,2), stok DECIMAL(18,4));
INSERT INTO seed_bahan VALUES
 ('BHN-001',72000,7000),('BHN-002',36000,4000),('BHN-003',38000,3000),('BHN-004',36000,2000),
 ('BHN-005',18000,1500),('BHN-006',22000,800),('BHN-007',6000,500),('BHN-008',6000,2000),
 ('BHN-009',17000,3000),('BHN-010',28000,3000),('BHN-011',36000,3000),('BHN-012',52000,60),
 ('BHN-013',55000,1000),('BHN-014',14000,500),('BHN-015',8000,300),('BHN-016',85000,300);

INSERT INTO bahan_riwayat_harga (bahan_id, tanggal_berlaku, harga_kemasan, sumber, dibuat_oleh)
SELECT b.id, CURDATE() - INTERVAL 30 DAY, s.harga, 'AWAL', @uid FROM bahan b JOIN seed_bahan s ON s.kode = b.kode;
INSERT INTO transaksi_stok (bahan_id, tanggal, jenis, qty, harga_satuan, saldo_setelah, ref_tipe, alasan, dibuat_oleh)
SELECT b.id, CURDATE() - INTERVAL 10 DAY, 'SALDO_AWAL', s.stok, s.harga / b.isi_kemasan, s.stok, 'MANUAL', 'Saldo awal / stok opname', @uid
FROM bahan b JOIN seed_bahan s ON s.kode = b.kode;
UPDATE bahan b JOIN seed_bahan s ON s.kode = b.kode SET b.stok_saldo = s.stok, b.harga_rata = s.harga / b.isi_kemasan;
DROP TEMPORARY TABLE seed_bahan;

-- Pembelian ayam 7 hari lalu: 2 kg @ Rp38.000 (naik dari Rp36.000) -> rata-rata tertimbang 36,8 per g
INSERT INTO pembelian (no_pembelian, tanggal, pemasok, catatan, dibuat_oleh)
VALUES ('PB-SEED-001', CURDATE() - INTERVAL 7 DAY, 'Pasar Johar - Pak Karto', 'Contoh pembelian awal', @uid);
INSERT INTO pembelian_item (pembelian_id, bahan_id, jml_kemasan, harga_kemasan)
SELECT p.id, b.id, 2, 38000 FROM pembelian p, bahan b WHERE p.no_pembelian='PB-SEED-001' AND b.kode='BHN-011';
INSERT INTO bahan_riwayat_harga (bahan_id, tanggal_berlaku, harga_kemasan, sumber, pembelian_id, dibuat_oleh)
SELECT b.id, CURDATE() - INTERVAL 7 DAY, 38000, 'PEMBELIAN', p.id, @uid FROM bahan b, pembelian p WHERE b.kode='BHN-011' AND p.no_pembelian='PB-SEED-001';
INSERT INTO transaksi_stok (bahan_id, tanggal, jenis, qty, harga_satuan, saldo_setelah, ref_tipe, ref_id, dibuat_oleh)
SELECT b.id, CURDATE() - INTERVAL 7 DAY, 'PEMBELIAN', 2000, 38.000000, 5000, 'PEMBELIAN', p.id, @uid FROM bahan b, pembelian p WHERE b.kode='BHN-011' AND p.no_pembelian='PB-SEED-001';
UPDATE bahan SET stok_saldo = 5000, harga_rata = 36.800000 WHERE kode = 'BHN-011';

-- Komponen & resep bertingkat
INSERT INTO komponen (kode, nama, satuan_hasil, yield_qty, catatan) VALUES
 ('K-001','Bumbu Dasar Kuning', 'g',     1000, 'Dipakai oleh Nasi Kuning dan Ayam Goreng'),
 ('K-002','Nasi Kuning',        'porsi', 20,   'Resep 20 porsi'),
 ('K-003','Ayam Goreng',        'porsi', 20,   'Resep 20 porsi'),
 ('K-004','Sambal',             'porsi', 20,   'Memakai Sambal Dasar Merah'),
 ('K-005','Nasi Putih',         'porsi', 20,   'Resep 20 porsi'),
 ('K-006','Telur Balado',       'porsi', 20,   'Memakai Sambal Dasar Merah'),
 ('K-007','Sambal Dasar Merah', 'g',     1000, 'Dipakai oleh Sambal dan Telur Balado'),
 ('K-008','Kemasan Nasi Kotak', 'porsi', 1,    'Kotak nasi 1 pcs per porsi');

CREATE TEMPORARY TABLE seed_ki (komp VARCHAR(20), bahan VARCHAR(20), sub VARCHAR(20), qty DECIMAL(18,4), satuan VARCHAR(10));
INSERT INTO seed_ki VALUES
 ('K-001','BHN-003',NULL,300,'g'), ('K-001','BHN-004',NULL,200,'g'), ('K-001','BHN-005',NULL,200,'g'),
 ('K-001','BHN-006',NULL,100,'g'), ('K-001','BHN-007',NULL,50,'g'),  ('K-001','BHN-008',NULL,30,'g'),
 ('K-001','BHN-002',NULL,120,'mL'),
 ('K-002','BHN-001',NULL,2000,'g'), ('K-002','BHN-010',NULL,600,'mL'), ('K-002','BHN-008',NULL,20,'g'),
 ('K-002',NULL,'K-001',200,'g'),
 ('K-003','BHN-011',NULL,3000,'g'), ('K-003','BHN-002',NULL,1500,'mL'), ('K-003','BHN-008',NULL,20,'g'),
 ('K-003',NULL,'K-001',400,'g'),
 ('K-004','BHN-009',NULL,20,'g'), ('K-004',NULL,'K-007',400,'g'),
 ('K-005','BHN-001',NULL,2000,'g'),
 ('K-006','BHN-012',NULL,20,'butir'), ('K-006','BHN-002',NULL,150,'mL'), ('K-006',NULL,'K-007',300,'g'),
 ('K-007','BHN-013',NULL,600,'g'), ('K-007','BHN-003',NULL,150,'g'), ('K-007','BHN-004',NULL,100,'g'),
 ('K-007','BHN-014',NULL,100,'g'), ('K-007','BHN-015',NULL,10,'g'),  ('K-007','BHN-008',NULL,20,'g'),
 ('K-007','BHN-002',NULL,100,'mL'),
 ('K-008','BHN-016',NULL,1,'pcs');
INSERT INTO komponen_item (komponen_id, bahan_id, sub_komponen_id, qty, satuan)
SELECT k.id, b.id, sk.id, s.qty, s.satuan FROM seed_ki s JOIN komponen k ON k.kode = s.komp
LEFT JOIN bahan b ON b.kode = s.bahan LEFT JOIN komponen sk ON sk.kode = s.sub;
DROP TEMPORARY TABLE seed_ki;

INSERT INTO menu (kode, nama, jenis_layanan, harga_jual) VALUES
 ('M-001','Nasi Kotak A',      'NASI_KOTAK', 25000),
 ('M-002','Nasi Kotak B',      'NASI_KOTAK', 27000),
 ('M-003','Prasmanan Standar', 'PRASMANAN',  35000);
CREATE TEMPORARY TABLE seed_mi (menu VARCHAR(20), komp VARCHAR(20), qty DECIMAL(18,4), satuan VARCHAR(10));
INSERT INTO seed_mi VALUES
 ('M-001','K-002',1,'porsi'),('M-001','K-003',1,'porsi'),('M-001','K-004',1,'porsi'),('M-001','K-008',1,'porsi'),
 ('M-002','K-005',1,'porsi'),('M-002','K-003',1,'porsi'),('M-002','K-006',1,'porsi'),('M-002','K-008',1,'porsi'),
 ('M-003','K-002',1,'porsi'),('M-003','K-003',1,'porsi'),('M-003','K-006',1,'porsi'),('M-003','K-004',1,'porsi');
INSERT INTO menu_item (menu_id, komponen_id, qty, satuan)
SELECT m.id, k.id, s.qty, s.satuan FROM seed_mi s JOIN menu m ON m.kode = s.menu JOIN komponen k ON k.kode = s.komp;
DROP TEMPORARY TABLE seed_mi;

INSERT INTO resep_riwayat (jenis, ref_id, versi, isi, catatan, user_id)
SELECT 'KOMPONEN', id, 1, '(resep awal dari data contoh)', 'Versi awal', @uid FROM komponen;
INSERT INTO resep_riwayat (jenis, ref_id, versi, isi, catatan, user_id)
SELECT 'MENU', id, 1, '(resep awal dari data contoh)', 'Versi awal', @uid FROM menu;

INSERT INTO pelanggan (nama, telepon, alamat, tipe) VALUES
 ('PT Maju Jaya',          '024-7600111',    'Jl. Pemuda No. 12, Semarang',      'KANTOR'),
 ('Ibu Ratna Wulandari',   '0812-3456-7890', 'Jl. Setiabudi No. 5, Semarang',    'KELUARGA'),
 ('CV Sinar Abadi',        '024-8311222',    'Jl. Majapahit No. 88, Semarang',   'KANTOR'),
 ('Dinas Pendidikan Kota', '024-3510333',    'Jl. Pandanaran No. 3, Semarang',   'KANTOR'),
 ('Bu Sari Handayani',     '0857-1122-3344', 'Jl. Gajah Mada No. 21, Semarang',  'KELUARGA');

INSERT INTO pesanan (no_pesanan, pelanggan_id, tanggal_pesan, tanggal_acara, tanggal_produksi, jenis_layanan, status, catatan, dibuat_oleh) VALUES
 (CONCAT('PSN-', DATE_FORMAT(CURDATE() - INTERVAL 6 DAY, '%Y%m%d'), '-001'), (SELECT id FROM pelanggan WHERE nama='PT Maju Jaya'),
   CURDATE() - INTERVAL 6 DAY, CURDATE() + INTERVAL 5 DAY, CURDATE() + INTERVAL 5 DAY, 'NASI_KOTAK', 'DIKONFIRMASI', 'Rapat tahunan', @uid),
 (CONCAT('PSN-', DATE_FORMAT(CURDATE() - INTERVAL 4 DAY, '%Y%m%d'), '-001'), (SELECT id FROM pelanggan WHERE nama='Ibu Ratna Wulandari'),
   CURDATE() - INTERVAL 4 DAY, CURDATE() + INTERVAL 5 DAY, CURDATE() + INTERVAL 5 DAY, 'PRASMANAN', 'DIKONFIRMASI', 'Syukuran keluarga', @uid),
 (CONCAT('PSN-', DATE_FORMAT(CURDATE() - INTERVAL 3 DAY, '%Y%m%d'), '-001'), (SELECT id FROM pelanggan WHERE nama='CV Sinar Abadi'),
   CURDATE() - INTERVAL 3 DAY, CURDATE() + INTERVAL 3 DAY, CURDATE() + INTERVAL 3 DAY, 'NASI_KOTAK', 'DIKONFIRMASI', 'Pelatihan karyawan', @uid),
 (CONCAT('PSN-', DATE_FORMAT(CURDATE() - INTERVAL 2 DAY, '%Y%m%d'), '-001'), (SELECT id FROM pelanggan WHERE nama='Dinas Pendidikan Kota'),
   CURDATE() - INTERVAL 2 DAY, CURDATE() + INTERVAL 1 DAY, CURDATE() + INTERVAL 1 DAY, 'NASI_KOTAK', 'DIKONFIRMASI', 'Contoh pesanan H-1 (sudah terkunci)', @uid),
 (CONCAT('PSN-', DATE_FORMAT(CURDATE() - INTERVAL 2 DAY, '%Y%m%d'), '-002'), (SELECT id FROM pelanggan WHERE nama='Bu Sari Handayani'),
   CURDATE() - INTERVAL 2 DAY, CURDATE() + INTERVAL 2 DAY, CURDATE() + INTERVAL 2 DAY, 'NASI_KOTAK', 'DIKONFIRMASI', 'Contoh pesanan tepat H-2 (batas terakhir)', @uid);

INSERT INTO pesanan_item (pesanan_id, menu_id, porsi)
SELECT p.id, m.id, x.porsi FROM (
  SELECT 6 AS d, 1 AS n, 'M-001' AS kode, 300 AS porsi UNION ALL
  SELECT 6, 1, 'M-002', 100 UNION ALL
  SELECT 4, 1, 'M-003', 150 UNION ALL
  SELECT 3, 1, 'M-001', 100 UNION ALL
  SELECT 2, 1, 'M-002', 200 UNION ALL
  SELECT 2, 2, 'M-001', 120) x
JOIN pesanan p ON p.no_pesanan = CONCAT('PSN-', DATE_FORMAT(CURDATE() - INTERVAL x.d DAY, '%Y%m%d'), '-00', x.n)
JOIN menu m ON m.kode = x.kode;

INSERT INTO pesanan_riwayat (pesanan_id, user_id, aksi, nilai_baru, alasan)
SELECT id, @uid, 'BUAT', 'Data awal contoh', 'Pesanan dibuat' FROM pesanan;
