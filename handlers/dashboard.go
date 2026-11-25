package handlers

import (
	"net/http"

	"katering/services"
)

type bar struct {
	X, H, Y int
	Label   string
	Porsi   int64
}

type dashView struct {
	*services.DashboardData
	Bars []bar
	Max  int64
}

// GET /dashboard (dilindungi). Ringkasan produksi dan persediaan dari data sebenarnya.
func (a *App) dashboard(w http.ResponseWriter, r *http.Request) {
	d, err := a.Svc.Dashboard()
	if err != nil {
		a.redirect(w, r, "/login", "danger", a.errMsg(err))
		return
	}
	v := dashView{DashboardData: d}
	for _, x := range d.PorsiPerTanggal {
		if x.Porsi > v.Max {
			v.Max = x.Porsi
		}
	}
	for i, x := range d.PorsiPerTanggal {
		h := 0
		if v.Max > 0 {
			h = int(float64(x.Porsi) / float64(v.Max) * 180)
		}
		lbl := x.Tanggal
		if len(lbl) >= 10 {
			lbl = lbl[8:10] + "/" + lbl[5:7]
		}
		v.Bars = append(v.Bars, bar{X: 30 + i*62, H: h, Y: 200 - h, Label: lbl, Porsi: x.Porsi})
	}
	s := sessionFrom(r)
	a.render(w, r, "dashboard.html", http.StatusOK, PageData{Title: "Dashboard", Active: "dashboard", Data: v,
		ExpiresAt: s.ExpiresAt.In(a.Loc).Format("02-01-2006 15:04 MST")})
}
