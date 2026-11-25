// Perintah untuk membuat akun Admin pertama (atau mereset password Admin).
// Tidak ada halaman registrasi publik; akun Admin hanya dibuat lewat terminal oleh pengelola server.
//
// Contoh:
//
//	go run ./cmd/createadmin -nama "Ibu Admin" -username admin -email admin@dapuribu.id
//	go run ./cmd/createadmin -reset -email admin@dapuribu.id
//
// Password dibaca dari variabel ADMIN_PASSWORD atau diminta di terminal (tidak ditampilkan).
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"katering/config"
	"katering/database"
	"katering/services"
)

func readPassword(prompt string) string {
	fmt.Fprint(os.Stderr, prompt)
	off := exec.Command("stty", "-echo")
	off.Stdin = os.Stdin
	hidden := off.Run() == nil
	if hidden {
		defer func() {
			on := exec.Command("stty", "echo")
			on.Stdin = os.Stdin
			on.Run()
			fmt.Fprintln(os.Stderr)
		}()
	}
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.TrimRight(line, "\r\n")
}

func main() {
	nama := flag.String("nama", "", "nama lengkap Admin")
	username := flag.String("username", "", "username (huruf kecil/angka)")
	email := flag.String("email", "", "email Admin (dipakai untuk login)")
	reset := flag.Bool("reset", false, "reset password akun yang sudah ada (berdasarkan -email)")
	flag.Parse()

	pw := os.Getenv("ADMIN_PASSWORD")
	if pw == "" {
		pw = readPassword("Password (8-72 karakter): ")
		if c := readPassword("Ulangi password: "); c != pw {
			fmt.Fprintln(os.Stderr, "Password tidak sama.")
			os.Exit(1)
		}
	}

	db, err := database.Connect(config.Load())
	if err != nil {
		fmt.Fprintln(os.Stderr, "Gagal terhubung ke database:", err)
		os.Exit(1)
	}
	defer db.Close()
	auth := services.NewAuth(db, 0, 0)

	if *reset {
		err = auth.ResetPassword(*email, pw)
		if err == nil {
			fmt.Println("Password berhasil direset; semua session akun tersebut dihancurkan.")
		}
	} else {
		var id int64
		id, err = auth.CreateAdmin(*nama, *username, *email, pw)
		if err == nil {
			fmt.Printf("Akun Admin berhasil dibuat (id=%d, email=%s).\n", id, strings.ToLower(strings.TrimSpace(*email)))
		}
	}
	if err != nil {
		var ie *services.InputError
		if errors.As(err, &ie) {
			fmt.Fprintln(os.Stderr, "Gagal:", ie.Msg)
		} else {
			fmt.Fprintln(os.Stderr, "Gagal:", err)
		}
		os.Exit(1)
	}
}
