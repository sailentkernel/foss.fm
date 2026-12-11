package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/sailentkernel/navidrome-viewer/internal/accounts"
	"github.com/sailentkernel/navidrome-viewer/internal/config"
	"github.com/sailentkernel/navidrome-viewer/internal/historyimport"
	"github.com/sailentkernel/navidrome-viewer/internal/httpapi"
	"github.com/sailentkernel/navidrome-viewer/internal/viewer"
)

func main() {
	if handled, err := historyimport.RunSQLiteWorker(os.Args[1:], os.Stdout); handled {
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if len(args) > 0 {
		return manageToken(ctx, cfg, args)
	}
	app, err := viewer.OpenAccounts(ctx, cfg, true)
	if err != nil {
		return fmt.Errorf("open foss.fm data: %w", err)
	}
	defer app.Close()
	cfg.AdminPassword = ""
	return serve(ctx, cfg, app)
}

func manageToken(ctx context.Context, cfg config.Config, args []string) error {
	const usage = "usage: dashboard token <rotate|revoke> --account USER"
	if len(args) < 2 || args[0] != "token" || (args[1] != "rotate" && args[1] != "revoke") {
		return errors.New(usage)
	}
	flags := flag.NewFlagSet("dashboard token "+args[1], flag.ContinueOnError)
	username := flags.String("account", "", "foss.fm username")
	if err := flags.Parse(args[2:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *username == "" || flags.NArg() != 0 {
		return errors.New(usage)
	}
	db, err := accounts.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer db.Close()
	profile, err := db.Profile(ctx, accounts.NormalizeUsername(*username))
	if err != nil {
		return fmt.Errorf("find foss.fm account: %w", err)
	}
	if args[1] == "revoke" {
		return db.RevokeListenBrainzToken(ctx, profile.ID)
	}
	token, err := db.RotateListenBrainzToken(ctx, profile.ID, time.Now())
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(os.Stdout, token)
	return err
}

func serve(ctx context.Context, cfg config.Config, app *viewer.Accounts) error {
	listener, err := net.Listen("tcp", cfg.ListenAddr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	server := &http.Server{
		Handler:           httpapi.New(app, cfg, httpapi.Assets("web/dist")),
		ReadHeaderTimeout: 5 * time.Second,
		MaxHeaderBytes:    32 << 10,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       time.Minute,
	}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if server.Shutdown(shutdown) != nil {
			server.Close()
		}
	}()
	log.Printf("Dashboard listening on %s", listener.Addr())
	app.Store.Record(ctx, accounts.Event{Event: "server_started"}, time.Now())
	err = server.Serve(listener)
	cancel()
	<-stopped
	logCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer stop()
	app.Store.Record(logCtx, accounts.Event{Event: "server_stopped"}, time.Now())
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
