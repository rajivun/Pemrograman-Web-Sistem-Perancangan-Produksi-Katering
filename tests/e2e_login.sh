#!/bin/bash
# Uji ujung-ke-ujung login/logout terhadap server yang sedang berjalan.
# Pemakaian: BASE=http://localhost:8080 EMAIL=admin@dapuribu.id PASS='Rahasia#2026' ./tests/e2e_login.sh
# Opsional: DB_CHECK="mariadb -uroot katering_dapur_ibu -N -e" untuk pemeriksaan tabel sessions.
BASE=${BASE:-http://localhost:8080}; EMAIL=${EMAIL:-admin@dapuribu.id}; PASS=${PASS:-Rahasia#2026}
T=$(mktemp -d); pass=0; fail=0
ok()  { echo "  [LULUS] $1"; pass=$((pass+1)); }
bad() { echo "  [GAGAL] $1  (didapat: $2)"; fail=$((fail+1)); }
chk() { [ "$2" = "$3" ] && ok "$1" || bad "$1" "$2"; }
has() { grep -qi -- "$2" "$3" && ok "$1" || bad "$1" "tidak ditemukan: $2"; }
code() { curl -s -o "$T/b" -D "$T/h" -w '%{http_code}' "$@"; }
csrf() { grep -o 'name="_csrf" value="[^"]*"' "$1" | head -1 | sed 's/.*value="//; s/"$//'; }

echo "1. Proteksi halaman"
chk "GET /dashboard tanpa login -> 303" "$(code $BASE/dashboard)" 303
has "dialihkan ke /login" "location: /login" "$T/h"
chk "GET / tanpa login -> 303 /login" "$(code $BASE/)" 303

echo "2. Form login"
J="$T/j1"; chk "GET /login -> 200" "$(code -c $J $BASE/login)" 200
TOK=$(csrf "$T/b"); [ -n "$TOK" ] && ok "form memuat token CSRF" || bad "token CSRF" "kosong"
has "cookie CSRF HttpOnly" "httponly" "$T/h"
has "tanpa cache (no-store)" "cache-control: no-store" "$T/h"
has "ada field email & password" 'name="password"' "$T/b"

echo "3. Login gagal"
JX="$T/jx"; code -c $JX $BASE/login >/dev/null
chk "tanpa token CSRF -> 403" "$(code -b $JX -c $JX -d "email=$EMAIL&password=$PASS" $BASE/login)" 403
chk "token CSRF salah -> 403" "$(code -b $JX -c $JX -d "_csrf=palsu&email=$EMAIL&password=$PASS" $BASE/login)" 403
chk "password salah -> 401" "$(code -b $J -c $J --data-urlencode "_csrf=$TOK" --data-urlencode "email=$EMAIL" --data-urlencode "password=salahbanget" $BASE/login)" 401
MSG1=$(grep -o 'Email atau password salah[^<]*' "$T/b"); [ -n "$MSG1" ] && ok "pesan generik: \"$MSG1\"" || bad "pesan generik" "kosong"
! grep -q 'salahbanget' "$T/b" && ok "password tidak ditampilkan kembali" || bad "password dibocorkan" "ya"
chk "email tidak terdaftar -> 401" "$(code -b $J -c $J --data-urlencode "_csrf=$TOK" --data-urlencode "email=tidakada@dapuribu.id" --data-urlencode "password=apapun123" $BASE/login)" 401
MSG2=$(grep -o 'Email atau password salah[^<]*' "$T/b"); chk "pesan sama untuk email tak terdaftar (anti enumerasi)" "$MSG2" "$MSG1"
chk "format email salah -> 400" "$(code -b $J -c $J --data-urlencode "_csrf=$TOK" --data-urlencode "email=bukan-email" --data-urlencode "password=x" $BASE/login)" 400
chk "field kosong -> 400" "$(code -b $J -c $J --data-urlencode "_csrf=$TOK" --data-urlencode "email=" --data-urlencode "password=" $BASE/login)" 400
chk "SQL injection di email ditolak (400/401)" "$(code -b $J -c $J --data-urlencode "_csrf=$TOK" --data-urlencode "email=' OR '1'='1" --data-urlencode "password=' OR '1'='1" $BASE/login | sed 's/400/4xx/;s/401/4xx/')" 4xx
chk "tetap tidak bisa buka dashboard" "$(code -b $J $BASE/dashboard)" 303

echo "4. Login berhasil"
chk "email huruf besar + spasi tetap diterima -> 303" "$(code -b $J -c $J --data-urlencode "_csrf=$TOK" --data-urlencode "email=  ${EMAIL^^} " --data-urlencode "password=$PASS" $BASE/login)" 303
has "diarahkan ke /dashboard" "location: /dashboard" "$T/h"
has "cookie session HttpOnly" "set-cookie: dapur_session=.*httponly" "$T/h"
has "cookie session SameSite=Lax" "set-cookie: dapur_session=.*samesite=lax" "$T/h"
chk "GET /dashboard dengan session -> 200" "$(code -b $J $BASE/dashboard)" 200
has "dashboard menampilkan nama Admin" "Ibu Admin" "$T/b"
has "dashboard no-store" "cache-control: no-store" "$T/h"
chk "GET /login saat sudah login -> 303 /dashboard" "$(code -b $J $BASE/login)" 303

echo "5. Regenerasi session"
OLD=$(grep -P '\tdapur_session\t' $J | cut -f7)
J2="$T/j2"; code -c $J2 $BASE/login >/dev/null; TOK2=$(csrf "$T/b")
HOST=$(echo "$BASE" | sed 's#.*//##; s#[:/].*##')
printf '%s\tFALSE\t/\tFALSE\t0\tdapur_session\t%s\n' "$HOST" "$OLD" >> "$J2"
chk "session lama masih sah sebelum login ulang" "$(code -H "Cookie: dapur_session=$OLD" $BASE/dashboard)" 200
chk "login ulang membawa cookie session lama -> 303" "$(code -b $J2 -c $J2 --data-urlencode "_csrf=$TOK2" --data-urlencode "email=$EMAIL" --data-urlencode "password=$PASS" $BASE/login)" 303
NEW=$(grep -P '\tdapur_session\t' $J2 | tail -1 | cut -f7)
[ -n "$NEW" ] && [ "$NEW" != "$OLD" ] && ok "token session berganti setelah login" || bad "token berganti" "sama/kosong"
chk "token lama dihancurkan (tidak lagi berlaku)" "$(code -H "Cookie: dapur_session=$OLD" $BASE/dashboard)" 303
chk "token baru berlaku" "$(code -H "Cookie: dapur_session=$NEW" $BASE/dashboard)" 200

echo "6. Logout"
J=$J2
chk "GET /logout tidak diizinkan (405)" "$(code -b $J $BASE/logout)" 405
chk "POST /logout tanpa CSRF -> 403" "$(code -b $J -X POST $BASE/logout)" 403
chk "POST /logout dengan CSRF salah -> 403" "$(code -b $J -d "_csrf=palsu" $BASE/logout)" 403
chk "session tetap sah setelah logout ditolak" "$(code -b $J $BASE/dashboard)" 200
CS=$(csrf "$T/b")
chk "POST /logout dengan CSRF benar -> 303" "$(code -b $J -c $J -d "_csrf=$CS" $BASE/logout)" 303
has "diarahkan ke /login?info=logout" "location: /login?info=logout" "$T/h"
has "cookie session dihapus (Max-Age=0)" "set-cookie: dapur_session=;.*max-age=0" "$T/h"
chk "dashboard setelah logout -> 303 /login" "$(code -b $J $BASE/dashboard)" 303
chk "token lama dipakai ulang (replay) -> 303" "$(code -H "Cookie: dapur_session=$NEW" $BASE/dashboard)" 303
chk "halaman login menampilkan info logout" "$(code "$BASE/login?info=logout")" 200; has "pesan keluar" "telah keluar" "$T/b"

if [ -n "$DB_CHECK" ]; then
  echo "7. Database"
  N=$($DB_CHECK "SELECT COUNT(*) FROM sessions"); chk "tabel sessions kosong setelah logout" "$N" 0
  P=$($DB_CHECK "SELECT password FROM users WHERE email='$EMAIL'"); case "$P" in \$2*) ok "password tersimpan sebagai hash bcrypt";; *) bad "hash bcrypt" "$P";; esac
  [ "$P" != "$PASS" ] && ok "password bukan plaintext" || bad "plaintext" "ya"
  J3="$T/j3"; code -c $J3 $BASE/login >/dev/null; T3=$(csrf "$T/b")
  code -b $J3 -c $J3 --data-urlencode "_csrf=$T3" --data-urlencode "email=$EMAIL" --data-urlencode "password=$PASS" $BASE/login >/dev/null
  chk "session baru -> dashboard 200" "$(code -b $J3 $BASE/dashboard)" 200
  $DB_CHECK "UPDATE sessions SET expires_at = NOW() - INTERVAL 1 MINUTE"
  chk "session kedaluwarsa -> 303 /login" "$(code -b $J3 $BASE/dashboard)" 303
  code -b $J3 -c $J3 --data-urlencode "_csrf=$T3" --data-urlencode "email=$EMAIL" --data-urlencode "password=$PASS" $BASE/login >/dev/null
  $DB_CHECK "UPDATE sessions SET last_seen_at = NOW() - INTERVAL 3 HOUR"
  chk "session idle > batas -> 303 /login" "$(code -b $J3 $BASE/dashboard)" 303
fi

echo "8. Pembatasan percobaan (brute force)"
J4="$T/j4"; code -c $J4 $BASE/login >/dev/null; T4=$(csrf "$T/b"); last=""
for i in 1 2 3 4 5 6; do last=$(code -b $J4 -c $J4 --data-urlencode "_csrf=$T4" --data-urlencode "email=korban@dapuribu.id" --data-urlencode "password=tebakan$i" $BASE/login); echo "     percobaan $i -> $last"; done
chk "percobaan ke-6 diblokir (429)" "$last" 429
has "pesan tunggu" "Coba lagi dalam" "$T/b"
chk "login benar untuk akun lain tetap bisa" "$(code -b $J4 -c $J4 --data-urlencode "_csrf=$T4" --data-urlencode "email=$EMAIL" --data-urlencode "password=$PASS" $BASE/login)" 303

echo "9. Lain-lain"
chk "/static/ tanpa daftar direktori (404)" "$(code $BASE/static/)" 404
chk "CSS statis bisa dimuat (200)" "$(code $BASE/static/css/app.css)" 200
has "header X-Frame-Options" "x-frame-options: deny" "$T/h"
echo; echo "HASIL: $pass lulus, $fail gagal"; rm -rf "$T"; [ $fail -eq 0 ]
