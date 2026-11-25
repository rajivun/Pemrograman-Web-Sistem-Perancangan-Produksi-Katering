package services

import (
	"database/sql"
	"encoding/json"
	"math/big"
	"sort"
)

type BahanInfo struct {
	ID                      int64
	Kode, Nama, SatuanDasar string
	SatuanBeli              string
	IsiKemasan, Densitas    *big.Rat // Densitas nil bila tidak ada
	HargaRata, HargaKemasan *big.Rat // HargaKemasan = harga kemasan terakhir dari riwayat
	Stok                    *big.Rat
}

type Line struct {
	BahanID, SubID int64 // tepat satu yang non-nol
	Qty            *big.Rat
	Unit           string
}

type KompInfo struct {
	ID          int64
	Kode, Nama  string
	SatuanHasil string
	YieldQty    *big.Rat
	Versi       int
	Items       []Line
}

type MenuLine struct {
	KompID int64
	Qty    *big.Rat
	Unit   string
}

type MenuInfo struct {
	ID         int64
	Kode, Nama string
	Versi      int
	Items      []MenuLine
}

type Graph struct {
	Units UnitMap
	Bahan map[int64]*BahanInfo
	Komp  map[int64]*KompInfo
	Menu  map[int64]*MenuInfo
}

func nullR(n sql.NullString) *big.Rat {
	if !n.Valid {
		return nil
	}
	return R(n.String)
}

// LoadGraph memuat seluruh bahan, komponen, menu, dan satuan.
func LoadGraph(q Querier) (*Graph, error) {
	g := &Graph{Bahan: map[int64]*BahanInfo{}, Komp: map[int64]*KompInfo{}, Menu: map[int64]*MenuInfo{}}
	var err error
	if g.Units, err = LoadUnits(q); err != nil {
		return nil, err
	}
	rows, err := q.Query(`SELECT b.id, b.kode, b.nama, b.satuan_dasar, b.satuan_beli, b.isi_kemasan, b.densitas,
		b.harga_rata, h.harga_kemasan, b.stok_saldo
		FROM bahan b LEFT JOIN v_harga_terakhir h ON h.bahan_id = b.id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		b := &BahanInfo{}
		var isi, hr, st string
		var dens, hk sql.NullString
		if err := rows.Scan(&b.ID, &b.Kode, &b.Nama, &b.SatuanDasar, &b.SatuanBeli, &isi, &dens, &hr, &hk, &st); err != nil {
			rows.Close()
			return nil, err
		}
		b.IsiKemasan, b.Densitas, b.HargaRata, b.Stok = R(isi), nullR(dens), R(hr), R(st)
		b.HargaKemasan = nullR(hk)
		if b.HargaKemasan == nil {
			b.HargaKemasan = mul(b.HargaRata, b.IsiKemasan)
		}
		g.Bahan[b.ID] = b
	}
	rows.Close()

	rows, err = q.Query("SELECT id, kode, nama, satuan_hasil, yield_qty, versi FROM komponen")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		k := &KompInfo{}
		var y string
		if err := rows.Scan(&k.ID, &k.Kode, &k.Nama, &k.SatuanHasil, &y, &k.Versi); err != nil {
			rows.Close()
			return nil, err
		}
		k.YieldQty = R(y)
		g.Komp[k.ID] = k
	}
	rows.Close()

	rows, err = q.Query("SELECT komponen_id, bahan_id, sub_komponen_id, qty, satuan FROM komponen_item ORDER BY id")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var kid int64
		var bid, sid sql.NullInt64
		var qty string
		var l Line
		if err := rows.Scan(&kid, &bid, &sid, &qty, &l.Unit); err != nil {
			rows.Close()
			return nil, err
		}
		l.BahanID, l.SubID, l.Qty = bid.Int64, sid.Int64, R(qty)
		if k := g.Komp[kid]; k != nil {
			k.Items = append(k.Items, l)
		}
	}
	rows.Close()

	rows, err = q.Query("SELECT id, kode, nama, versi FROM menu")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		m := &MenuInfo{}
		if err := rows.Scan(&m.ID, &m.Kode, &m.Nama, &m.Versi); err != nil {
			rows.Close()
			return nil, err
		}
		g.Menu[m.ID] = m
	}
	rows.Close()

	rows, err = q.Query("SELECT menu_id, komponen_id, qty, satuan FROM menu_item ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var mid int64
		var ml MenuLine
		var qty string
		if err := rows.Scan(&mid, &ml.KompID, &qty, &ml.Unit); err != nil {
			return nil, err
		}
		ml.Qty = R(qty)
		if m := g.Menu[mid]; m != nil {
			m.Items = append(m.Items, ml)
		}
	}
	return g, rows.Err()
}

// WouldCreateCycle: apakah menambahkan "parent memakai sub" membentuk siklus?
// Siklus terjadi bila sub == parent atau parent dapat dicapai dari sub.
func (g *Graph) WouldCreateCycle(parent, sub int64) bool {
	if parent == sub {
		return true
	}
	seen := map[int64]bool{}
	var walk func(id int64) bool
	walk = func(id int64) bool {
		if id == parent {
			return true
		}
		if seen[id] {
			return false
		}
		seen[id] = true
		if k := g.Komp[id]; k != nil {
			for _, l := range k.Items {
				if l.SubID != 0 && walk(l.SubID) {
					return true
				}
			}
		}
		return false
	}
	return walk(sub)
}

// TopoOrder mengembalikan ID komponen dengan INDUK SEBELUM ANAK. Galat bila ada siklus.
func (g *Graph) TopoOrder() ([]int64, error) {
	ids := make([]int64, 0, len(g.Komp))
	for id := range g.Komp {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	state := map[int64]int{}
	var post []int64
	var visit func(id int64) error
	visit = func(id int64) error {
		state[id] = 1
		for _, l := range g.Komp[id].Items {
			if l.SubID == 0 {
				continue
			}
			switch state[l.SubID] {
			case 1:
				return UErr("Siklus resep terdeteksi pada komponen %s", g.Komp[l.SubID].Kode)
			case 0:
				if err := visit(l.SubID); err != nil {
					return err
				}
			}
		}
		state[id] = 2
		post = append(post, id) // anak masuk lebih dulu daripada induk
		return nil
	}
	for _, id := range ids {
		if state[id] == 0 {
			if err := visit(id); err != nil {
				return nil, err
			}
		}
	}
	for i, j := 0, len(post)-1; i < j; i, j = i+1, j-1 {
		post[i], post[j] = post[j], post[i]
	}
	return post, nil
}

// MenuToKompNeed menerjemahkan {menu: porsi} menjadi kebutuhan komponen tingkat pertama
// (satuan dasar dimensi hasil komponen). Kebutuhan komponen yang sama dari beberapa menu DIJUMLAHKAN
// di sini, sebelum diuraikan lebih jauh.
func (g *Graph) MenuToKompNeed(menuPorsi map[int64]*big.Rat) (map[int64]*big.Rat, error) {
	need := map[int64]*big.Rat{}
	for mid, porsi := range menuPorsi {
		m := g.Menu[mid]
		if m == nil {
			return nil, UErr("Menu id %d tidak ditemukan", mid)
		}
		for _, ml := range m.Items {
			k := g.Komp[ml.KompID]
			qb, err := g.Units.ToBaseDim(mul(ml.Qty, porsi), ml.Unit, g.Units[k.SatuanHasil].Dimensi)
			if err != nil {
				return nil, UErr("Menu %s, komponen %s: %s", m.Kode, k.Kode, err.Error())
			}
			need[k.ID] = add(orZero(need[k.ID]), qb)
		}
	}
	return need, nil
}

// ExplodeKomp menguraikan kebutuhan komponen sampai ke bahan baku.
//
// Mencegah hitung ganda: setiap komponen DIPROSES TEPAT SATU KALI dengan TOTAL kebutuhannya.
// Komponen diurutkan topologis (induk sebelum anak), sehingga ketika sebuah komponen
// (mis. Bumbu Dasar Kuning) diproses, semua pemakainya sudah menyumbang kebutuhan.
func (g *Graph) ExplodeKomp(kompNeed map[int64]*big.Rat) (map[int64]*big.Rat, error) {
	order, err := g.TopoOrder()
	if err != nil {
		return nil, err
	}
	need := map[int64]*big.Rat{}
	for k, v := range kompNeed {
		need[k] = new(big.Rat).Set(v)
	}
	bahan := map[int64]*big.Rat{}
	for _, kid := range order {
		total := need[kid]
		if total == nil || total.Sign() == 0 {
			continue
		}
		k := g.Komp[kid]
		factor := div(total, mul(k.YieldQty, g.Units[k.SatuanHasil].Faktor)) // jumlah "resep penuh" (boleh pecahan)
		for _, l := range k.Items {
			if l.BahanID != 0 {
				b := g.Bahan[l.BahanID]
				q, err := g.Units.ToUnit(mul(l.Qty, factor), l.Unit, b.SatuanDasar, b.Densitas)
				if err != nil {
					return nil, UErr("Komponen %s, bahan %s: %s", k.Kode, b.Nama, err.Error())
				}
				bahan[b.ID] = add(orZero(bahan[b.ID]), q)
			} else {
				s := g.Komp[l.SubID]
				q, err := g.Units.ToBaseDim(mul(l.Qty, factor), l.Unit, g.Units[s.SatuanHasil].Dimensi)
				if err != nil {
					return nil, UErr("Komponen %s, sub-komponen %s: %s", k.Kode, s.Kode, err.Error())
				}
				need[s.ID] = add(orZero(need[s.ID]), q)
			}
		}
	}
	return bahan, nil
}

func (g *Graph) ExplodeMenus(menuPorsi map[int64]*big.Rat) (map[int64]*big.Rat, error) {
	kn, err := g.MenuToKompNeed(menuPorsi)
	if err != nil {
		return nil, err
	}
	return g.ExplodeKomp(kn)
}

// VersionJSON mencatat versi menu & komponen yang terlibat dalam suatu perhitungan.
func (g *Graph) VersionJSON(menuIDs []int64, kompNeed map[int64]*big.Rat) string {
	out := map[string]map[string]int{"menu": {}, "komponen": {}}
	for _, id := range menuIDs {
		if m := g.Menu[id]; m != nil {
			out["menu"][m.Kode] = m.Versi
		}
	}
	seen := map[int64]bool{}
	var walk func(id int64)
	walk = func(id int64) {
		if seen[id] || g.Komp[id] == nil {
			return
		}
		seen[id] = true
		out["komponen"][g.Komp[id].Kode] = g.Komp[id].Versi
		for _, l := range g.Komp[id].Items {
			if l.SubID != 0 {
				walk(l.SubID)
			}
		}
	}
	for id := range kompNeed {
		walk(id)
	}
	b, _ := json.Marshal(out)
	return string(b)
}

const (
	HargaRataRata = "RATA_RATA"
	HargaTerakhir = "TERAKHIR"
)

// PriceUnit = harga per satuan dasar bahan menurut dasar harga yang dipilih.
func (b *BahanInfo) PriceUnit(mode string) *big.Rat {
	latest := div(b.HargaKemasan, b.IsiKemasan)
	if mode == HargaTerakhir {
		return latest
	}
	if b.HargaRata.Sign() > 0 {
		return b.HargaRata
	}
	return latest
}

func (g *Graph) CostOf(bahan map[int64]*big.Rat, mode string) *big.Rat {
	total := rz()
	for id, q := range bahan {
		total = add(total, mul(q, g.Bahan[id].PriceUnit(mode)))
	}
	return total
}
