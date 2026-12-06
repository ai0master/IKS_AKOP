// Команда akop запускає локальний застосунок ІКС АКОП: сервер на 127.0.0.1 і вікно браузера.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"time"

	"akop/internal/framework"
	"akop/internal/server"
	"akop/internal/store"
	"akop/internal/ui"
)

// buildID задається при збірці: -ldflags "-X main.buildID=...".
var buildID = "dev"

func main() {
	dataDir := flag.String("data", "", "папка даних (типово: каталог конфігурації користувача/AKOP)")
	addr := flag.String("addr", "127.0.0.1:0", "адреса прослуховування (лише локальна)")
	noOpen := flag.Bool("no-open", false, "не відкривати вікно браузера")
	flag.Parse()

	dir := *dataDir
	if dir == "" {
		cfg, err := os.UserConfigDir()
		if err != nil {
			log.Fatalf("не вдалося визначити папку даних: %v", err)
		}
		dir = filepath.Join(cfg, "AKOP")
	}
	host, _ := os.Hostname()
	fw, err := framework.Load2024()
	if err != nil {
		log.Fatalf("довідник: %v", err)
	}
	st, err := store.Open(dir, host, fw)
	if err != nil {
		log.Fatalf("сховище: %v", err)
	}
	h, _, _ := net.SplitHostPort(*addr)
	if h != "127.0.0.1" && h != "localhost" && h != "::1" {
		log.Fatalf("адреса %q не локальна: застосунок слухає лише 127.0.0.1", *addr)
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("порт: %v", err)
	}
	url := "http://" + ln.Addr().String() + "/"
	srv := &http.Server{Handler: server.New(st, ui.FS(), buildID).Handler(), ReadHeaderTimeout: 10 * time.Second}
	fmt.Printf("ІКС АКОП (збірка %s) працює: %s\nДані: %s\nЗавершити: Ctrl+C\n", buildID, url, dir)

	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()
	if !*noOpen {
		openWindow(url)
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

// openWindow відкриває Edge у режимі застосунку (Windows) або браузер за замовчуванням.
func openWindow(url string) {
	var cmds [][]string
	switch runtime.GOOS {
	case "windows":
		cmds = [][]string{{"cmd", "/c", "start", "msedge", "--app=" + url}, {"rundll32", "url.dll,FileProtocolHandler", url}}
	case "darwin":
		cmds = [][]string{{"open", url}}
	default:
		cmds = [][]string{{"xdg-open", url}}
	}
	for _, c := range cmds {
		if exec.Command(c[0], c[1:]...).Start() == nil {
			return
		}
	}
	fmt.Println("Відкрийте адресу в браузері вручну:", url)
}
