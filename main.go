// Command doone keeps a list of small tasks, then hides that list while you
// work on exactly one of them.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/panos-zamos/doone/internal/store"
	"github.com/panos-zamos/doone/internal/web"
)

const usage = `doone — do one thing.

Usage:
  doone web [flags]    serve the interface on this machine

Flags for "web":
  --port <n>       port to listen on (default 7373)
  --store <path>   store file (default $DOONE_STORE, then the XDG data directory)
  --open           open the interface in your browser
  --verbose        log every request

doone stores everything in one JSON file on this machine. There is no account,
no server and no sync.
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "doone: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Print(usage)
		return nil
	}

	switch args[0] {
	case "web":
		return runWeb(args[1:])
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	default:
		fmt.Fprint(os.Stderr, usage)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func runWeb(args []string) error {
	fs := flag.NewFlagSet("doone web", flag.ContinueOnError)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	port := fs.Int("port", 7373, "port to listen on")
	path := fs.String("store", "", "store file")
	open := fs.Bool("open", false, "open the interface in your browser")
	verbose := fs.Bool("verbose", false, "log every request")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *path == "" {
		resolved, err := store.DefaultPath()
		if err != nil {
			return err
		}
		*path = resolved
	}

	level := slog.LevelWarn
	if *verbose {
		level = slog.LevelInfo
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	st := store.New(*path)
	// Read the store once before serving, so a broken file is reported at the
	// prompt rather than as a failed request later.
	if _, err := st.Load(); err != nil {
		return err
	}

	handler := http.Handler(web.New(st, web.WithLogger(log)))
	if *verbose {
		handler = logRequests(log, handler)
	}

	// 127.0.0.1, never a wildcard. This is one person's task list, and it does
	// not belong on the network.
	addr := net.JoinHostPort("127.0.0.1", fmt.Sprint(*port))
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}

	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	url := fmt.Sprintf("http://%s", addr)
	fmt.Printf("doone is at %s\nstore: %s\n", url, st.Path())
	if *open {
		openBrowser(log, url)
	}

	errs := make(chan error, 1)
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs <- err
			return
		}
		errs <- nil
	}()

	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}

	// Let anything in flight finish before the process goes.
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil {
		return fmt.Errorf("shut down: %w", err)
	}
	fmt.Println("\nstopped")
	return nil
}

func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Info("request",
			"method", r.Method, "path", r.URL.Path, "took", time.Since(start))
	})
}

// openBrowser is a convenience, never a requirement. A failure is reported and
// then ignored, because the address is already on screen.
func openBrowser(log *slog.Logger, url string) {
	var cmd string
	var args []string
	switch runtime.GOOS {
	case "darwin":
		cmd = "open"
	case "windows":
		cmd, args = "rundll32", []string{"url.dll,FileProtocolHandler"}
	default:
		cmd = "xdg-open"
	}
	if err := exec.Command(cmd, append(args, url)...).Start(); err != nil {
		log.Warn("could not open the browser", "error", err)
	}
}
