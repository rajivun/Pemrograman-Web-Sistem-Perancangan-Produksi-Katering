package services

import "math/big"

type Unit struct {
	Kode, Nama, Dimensi string
	Faktor              *big.Rat // jumlah satuan dasar dimensi per 1 satuan ini
}

type UnitMap map[string]Unit

func LoadUnits(q Querier) (UnitMap, error) {
	rows, err := q.Query("SELECT kode, nama, dimensi, faktor_dasar FROM units ORDER BY dimensi, faktor_dasar")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := UnitMap{}
	for rows.Next() {
		var u Unit
		var f string
		if err := rows.Scan(&u.Kode, &u.Nama, &u.Dimensi, &f); err != nil {
			return nil, err
		}
		u.Faktor = R(f)
		m[u.Kode] = u
	}
	return m, rows.Err()
}

// ToUnit mengonversi qty dari satuan "from" ke "to":
//   - satuan sejenis (dimensi sama): lewat faktor;
//   - massa <-> volume: hanya bila densitas (g/mL) tersedia, selain itu ditolak.
func (um UnitMap) ToUnit(qty *big.Rat, from, to string, densitas *big.Rat) (*big.Rat, error) {
	uf, ok1 := um[from]
	ut, ok2 := um[to]
	if !ok1 || !ok2 {
		return nil, UErr("Satuan %q atau %q tidak dikenal", from, to)
	}
	base := mul(qty, uf.Faktor)
	if uf.Dimensi == ut.Dimensi {
		return div(base, ut.Faktor), nil
	}
	hasDens := densitas != nil && densitas.Sign() > 0
	switch {
	case uf.Dimensi == "MASSA" && ut.Dimensi == "VOLUME" && hasDens:
		return div(div(base, densitas), ut.Faktor), nil // g / (g/mL) = mL
	case uf.Dimensi == "VOLUME" && ut.Dimensi == "MASSA" && hasDens:
		return div(mul(base, densitas), ut.Faktor), nil // mL x (g/mL) = g
	}
	return nil, UErr("Konversi %s (%s) ke %s (%s) tidak dapat dilakukan: bahan tidak memiliki densitas. "+
		"Isi densitas bahan (g per mL) atau gunakan satuan yang sejenis.", uf.Kode, uf.Dimensi, ut.Kode, ut.Dimensi)
}

// ToBaseDim mengonversi qty ke satuan dasar suatu dimensi (g, mL, atau pcs), tanpa densitas.
func (um UnitMap) ToBaseDim(qty *big.Rat, from, wantDim string) (*big.Rat, error) {
	uf, ok := um[from]
	if !ok {
		return nil, UErr("Satuan %q tidak dikenal", from)
	}
	if uf.Dimensi != wantDim {
		return nil, UErr("Satuan %s (%s) tidak sejenis dengan hasil komponen (%s)", uf.Kode, uf.Dimensi, wantDim)
	}
	return mul(qty, uf.Faktor), nil
}
