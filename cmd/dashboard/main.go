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
			return errors.New("usage: dashboard [rescan --start-date YYYY-MM-DD --end-date YYYY-MM-DD]")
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
	app, err := viewer.Open(ctx, cfg, dates == nil)
	if err != nil {
		return fmt.Errorf("open Viewer data: %w", err)
	}
	defer app.Close()
	if dates != nil {
		source, release := app.Active()
		defer release()
		if source == nil {
			return errors.New("configure a Maloja source before running rescan")
		}
		if err := source.Sync.Rescan(ctx, dates.start, dates.end); err != nil {
			return err
		}
		log.Printf("Rescanned %s through %s (exclusive)", dates.start.Format(calendar.DateLayout), dates.end.Format(calendar.DateLayout))
		return nil
	}
	return serve(ctx, cfg.ListenAddr, app)
}

func serve(ctx context.Context, addr string, app *viewer.Viewer) error {
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	server := &http.Server{
		Handler:           httpapi.New(app, httpapi.Assets("web/dist")),
		ReadHeaderTimeout: 5 * time.Second,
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
	err = server.Serve(listener)
	cancel()
	<-stopped
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

type rescanDates struct {
	start, end time.Time
}

func parseRescan(args []string) (*rescanDates, error) {
	command := flag.NewFlagSet("dashboard rescan", flag.ContinueOnError)
	from := command.String("start-date", "", "Inclusive Maloja-local date in YYYY-MM-DD format")
	until := command.String("end-date", "", "Exclusive Maloja-local date in YYYY-MM-DD format")
	if err := command.Parse(args); err != nil {
		return nil, err
	}
	start, startErr := calendar.ParseDate(*from)
	end, endErr := calendar.ParseDate(*until)
	if command.NArg() != 0 || startErr != nil || endErr != nil || !start.Before(end) {
		return nil, errors.New("usage: dashboard rescan --start-date YYYY-MM-DD --end-date YYYY-MM-DD (exclusive, later than start-date)")
	}
	return &rescanDates{start: start, end: end}, nil
}
