package handlers

import (
	"html/template"
	"net/url"
	"strings"

	"katering/services"
)

var bulan = []string{"", "Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}

// fmtNum: 12345.6700 -> "12.345,67" (pemisah ribuan titik, desimal koma, nol di belakang dibuang).
func fmtNum(s string, maxDec int) string {
	r := services.R(s)
	str := r.FloatString(maxDec)
	neg := strings.HasPrefix(str, "-")
	str = strings.TrimPrefix(str, "-")
	ip, fp, _ := strings.Cut(str, ".")
	fp = strings.TrimRight(fp, "0")
	var b strings.Builder
	for i, c := range ip {
		if i > 0 && (len(ip)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	out := b.String()
	if fp != "" {
		out += "," + fp
	}
	if neg && out != "0" {
		out = "−" + out
	}
	return out
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int:
		return intStr(int64(x))
	case int64:
		return intStr(x)
	}
	return ""
}

func intStr(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	if neg {
		return "-" + string(d)
	}
	return string(d)
}

func funcMap() template.FuncMap {
	return template.FuncMap{
		"initial": func(s string) string {
			r := []rune(strings.TrimSpace(s))
			if len(r) == 0 {
				return "?"
			}
			return strings.ToUpper(string(r[0]))
		},
		"num":  func(v any) string { return fmtNum(str(v), 4) },
		"num2": func(v any) string { return fmtNum(str(v), 2) },
		"rp":   func(v any) string { return "Rp " + fmtNum(str(v), 2) },
		"rp0":  func(v any) string { return "Rp " + fmtNum(str(v), 0) },
		"tgl": func(s string) string {
			if len(s) < 10 {
				return s
			}
			m := int(s[5]-'0')*10 + int(s[6]-'0')
			if m < 1 || m > 12 {
				return s
			}
			d := strings.TrimLeft(s[8:10], "0")
			return d + " " + bulan[m] + " " + s[0:4]
		},
		"tglw": func(s string) string { // tanggal + jam
			if len(s) < 16 {
				return s
			}
			m := int(s[5]-'0')*10 + int(s[6]-'0')
			if m < 1 || m > 12 {
				return s
			}
			return strings.TrimLeft(s[8:10], "0") + " " + bulan[m] + " " + s[0:4] + " " + s[11:16]
		},
		"jenis": func(s string) string {
			switch s {
			case "NASI_KOTAK":
				return "Nasi kotak"
			case "PRASMANAN":
				return "Prasmanan"
			}
			return s
		},
		"status": func(s string) string { // label + kelas badge
			switch s {
			case "DIKONFIRMASI":
				return "b-ok|Dikonfirmasi"
			case "DIPRODUKSI":
				return "b-warn|Diproduksi"
			case "SELESAI":
				return "b-info|Selesai"
			case "DIBATALKAN":
				return "b-danger|Dibatalkan"
			case "RENCANA":
				return "b-ok|Rencana"
			case "BELUM_DIHITUNG":
				return "b-mute|Belum dihitung"
			case "PEMBELIAN":
				return "b-ok|Pembelian"
			case "PEMAKAIAN":
				return "b-warn|Pemakaian"
			case "PENYESUAIAN":
				return "b-info|Penyesuaian"
			case "SALDO_AWAL":
				return "b-mute|Saldo awal"
			case "LEBIH":
				return "b-danger|Lebih"
			case "KURANG":
				return "b-warn|Kurang"
			case "SESUAI":
				return "b-ok|Sesuai"
			case "AWAL":
				return "b-mute|Awal"
			case "MANUAL":
				return "b-info|Manual"
			case "KOMPONEN":
				return "b-purple|Komponen"
			case "BAHAN":
				return "b-ok|Bahan"
			}
			return "b-mute|" + s
		},
		"cls": func(s string) string { c, _, _ := strings.Cut(s, "|"); return c },
		"lbl": func(s string) string { _, l, _ := strings.Cut(s, "|"); return l },
		"add": func(a, b int) int { return a + b },
		"seq": func(n int) []int {
			r := make([]int, n)
			for i := range r {
				r[i] = i
			}
			return r
		},
		"at": func(f url.Values, name string, i int) string {
			if v := f[name]; i < len(v) {
				return v[i]
			}
			return ""
		},
		"sel": func(a, b string) template.HTMLAttr {
			if a != "" && a == b {
				return "selected"
			}
			return ""
		},
		"chk": func(b bool) template.HTMLAttr {
			if b {
				return "checked"
			}
			return ""
		},
		"mul":    func(a, b int) int { return a * b },
		"list":   func(v ...string) []string { return v },
		"indent": func(d int) int { return d * 22 },
		"isZero": func(s string) bool { return services.R(s).Sign() == 0 },
		"pos":    func(s string) bool { return services.R(s).Sign() > 0 },
		"neg":    func(s string) bool { return services.R(s).Sign() < 0 },
	}
}
