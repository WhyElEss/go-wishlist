// Command wishlist serves a public gift list with anonymous reservations and a
// password-protected admin panel. All state lives in one JSON file under
// DATA_DIR; downloaded product images sit next to it in DATA_DIR/images.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "hashpw" {
		runHashpw()
		return
	}

	cfg, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}
	app, err := newApp(cfg)
	if err != nil {
		log.Fatal(err)
	}

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           app.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		// Adding an item fetches the shop page and its image inside the request.
		WriteTimeout: 90 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	app.background(func() { app.sweeper(ctx) })
	app.background(func() { app.priceRefresher(ctx) })
	app.background(func() { app.shrinkStoredImages(ctx) })

	// On SIGTERM: stop taking requests, let the ones in flight finish, then
	// wait for the background work (jobs stop at once; emails being sent
	// finish). main must not return before that: ListenAndServe returns as
	// soon as Shutdown starts, and returning then cut requests and mail off.
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), shutdownWait)
		defer cancel()
		if err := srv.Shutdown(sctx); err != nil {
			log.Printf("shutdown: %v", err)
		}
		if !app.waitBackground(sctx) {
			log.Printf("shutdown: background work still running after %s", shutdownWait)
		}
	}()

	log.Printf("wishlist %s listening on %s, data in %s", version, cfg.Listen, cfg.DataDir)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-stopped
	log.Printf("wishlist stopped")
}

// shutdownWait is how long a stop waits for requests and background work.
// docker-compose.yml gives the container stop_grace_period 30s, so Docker
// does not kill it first (its default is 10 s).
const shutdownWait = 25 * time.Second

// runHashpw reads a password from stdin and prints the ADMIN_PASSWORD_HASH line.
// On a terminal the input is hidden with stty (busybox has it in the image).
func runHashpw() {
	fmt.Fprint(os.Stderr, "Admin password: ")
	hidden := stty("-echo") == nil
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if hidden {
		stty("echo")
		fmt.Fprintln(os.Stderr)
	}
	if err != nil && line == "" {
		fmt.Fprintln(os.Stderr, "no password read")
		os.Exit(1)
	}
	pw := strings.TrimRight(line, "\r\n")
	if len(pw) < 8 {
		fmt.Fprintln(os.Stderr, "password must be at least 8 characters")
		os.Exit(1)
	}
	h, err := hashPassword(pw)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("ADMIN_PASSWORD_HASH=" + h)
}

// stty runs stty on the controlling terminal; it fails when stdin is not one.
func stty(arg string) error {
	cmd := exec.Command("stty", arg)
	cmd.Stdin = os.Stdin
	return cmd.Run()
}
