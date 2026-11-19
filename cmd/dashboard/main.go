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

	"github.com/sailentkernel/maloja-viewer/internal/accounts"
	"github.com/sailentkernel/maloja-viewer/internal/calendar"
	"github.com/sailentkernel/maloja-viewer/internal/config"
	"github.com/sailentkernel/maloja-viewer/internal/httpapi"
	"github.com/sailentkernel/maloja-viewer/internal/viewer"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string) error {
	var dates *rescanDates
	if len(args) != 0 {
		if args[0] != "rescan" {
			return errors.New("usage: dashboard [rescan --account USER --start-date YYYY-MM-DD --end-date YYYY-MM-DD]")
		}
		var err error
		dates, err = parseRescan(args[1:])
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	app, err := viewer.OpenAccounts(ctx, cfg, dates == nil)
	if err != nil {
		return fmt.Errorf("open Viewer data: %w", err)
	}
	defer app.Close()
	cfg.AdminPassword = ""
	if dates != nil {
		profile, err := app.Store.Profile(ctx, accounts.NormalizeUsername(dates.username))
		if err != nil {
			return fmt.Errorf("find rescan account: %w", err)
		}
		v, release, err := app.Acquire(ctx, profile.ID)
		if err != nil {
			return err
		}
		defer release()
		source, unpin := v.Active()
		defer unpin()
		if source == nil || source.Sync == nil {
			return errors.New("configure a Maloja source before running rescan")
		}
		if err := source.Sync.Rescan(ctx, dates.start, dates.end); err != nil {
			return err
		}
		log.Printf("Rescanned %s through %s (exclusive)", dates.start.Format(calendar.DateLayout), dates.end.Format(calendar.DateLayout))
		return nil
	}
	return serve(ctx, cfg, app)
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

type rescanDates struct {
	start, end time.Time
	username   string
}

func parseRescan(args []string) (*rescanDates, error) {
	command := flag.NewFlagSet("dashboard rescan", flag.ContinueOnError)
	username := command.String("account", "", "Viewer username")
	from := command.String("start-date", "", "Inclusive Maloja-local date in YYYY-MM-DD format")
	until := command.String("end-date", "", "Exclusive Maloja-local date in YYYY-MM-DD format")
	if err := command.Parse(args); err != nil {
		return nil, err
	}
	start, startErr := calendar.ParseDate(*from)
	end, endErr := calendar.ParseDate(*until)
	if command.NArg() != 0 || *username == "" || startErr != nil || endErr != nil || !start.Before(end) {
		return nil, errors.New("usage: dashboard rescan --account USER --start-date YYYY-MM-DD --end-date YYYY-MM-DD (exclusive, later than start-date)")
	}
	return &rescanDates{start: start, end: end, username: *username}, nil
}
