// Command bitfamine runs the game server and its admin tasks.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/praetorianer777/bitfamine/frontend"
	"github.com/praetorianer777/bitfamine/internal/auth"
	"github.com/praetorianer777/bitfamine/internal/config"
	"github.com/praetorianer777/bitfamine/internal/db"
	"github.com/praetorianer777/bitfamine/internal/web"
)

const usage = `usage: bitfamine <command> [flags]

commands:
  serve        run the web server
  migrate      apply pending database migrations
  invite       create a single-use invite link
  healthcheck  exit 0 if the local server answers /healthz (for Docker)
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	settings, err := config.FromEnv()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	commands := map[string]func(context.Context, config.Settings, []string) error{
		"serve":       cmdServe,
		"migrate":     cmdMigrate,
		"invite":      cmdInvite,
		"healthcheck": cmdHealthcheck,
	}
	run, ok := commands[os.Args[1]]
	if !ok {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err := run(ctx, settings, os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func openDB(ctx context.Context, settings config.Settings) (*sql.DB, error) {
	conn, err := db.Open(settings.DBPath)
	if err != nil {
		return nil, err
	}
	if _, err := db.Migrate(ctx, conn); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

func cmdMigrate(ctx context.Context, settings config.Settings, args []string) error {
	conn, err := db.Open(settings.DBPath)
	if err != nil {
		return err
	}
	defer conn.Close()
	applied, err := db.Migrate(ctx, conn)
	if err != nil {
		return err
	}
	if len(applied) == 0 {
		fmt.Println("database is up to date")
	} else {
		fmt.Println("applied migrations:", applied)
	}
	return nil
}

func cmdInvite(ctx context.Context, settings config.Settings, args []string) error {
	flags := flag.NewFlagSet("invite", flag.ExitOnError)
	admin := flags.Bool("admin", false, "the new account becomes an admin")
	days := flags.Int("days", 7, "days until the link expires")
	note := flags.String("note", "", "who the invite is for")
	flags.Parse(args)

	conn, err := openDB(ctx, settings)
	if err != nil {
		return err
	}
	defer conn.Close()
	token, err := auth.CreateInvite(ctx, conn,
		auth.InviteOptions{DaysValid: *days, GrantsAdmin: *admin, Note: *note}, time.Now())
	if err != nil {
		return err
	}
	fmt.Printf("%s/invite/%s\n", settings.BaseURL, token)
	return nil
}

func cmdServe(ctx context.Context, settings config.Settings, args []string) error {
	flags := flag.NewFlagSet("serve", flag.ExitOnError)
	host := flags.String("host", "127.0.0.1", "address to listen on")
	port := flags.Int("port", 8000, "port to listen on")
	flags.Parse(args)

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	conn, err := openDB(ctx, settings)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := auth.PurgeExpired(ctx, conn, time.Now()); err != nil {
		return err
	}

	server := &web.Server{DB: conn, Settings: settings, Frontend: frontend.Files(), Log: log}
	httpServer := &http.Server{
		Addr:              net.JoinHostPort(*host, strconv.Itoa(*port)),
		Handler:           server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	errs := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", httpServer.Addr)
		errs <- httpServer.ListenAndServe()
	}()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func cmdHealthcheck(ctx context.Context, settings config.Settings, args []string) error {
	flags := flag.NewFlagSet("healthcheck", flag.ExitOnError)
	port := flags.Int("port", 8000, "port the server listens on")
	flags.Parse(args)

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	url := fmt.Sprintf("http://127.0.0.1:%d/healthz", *port)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz answered %s", resp.Status)
	}
	return nil
}
