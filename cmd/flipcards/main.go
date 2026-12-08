package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/stupidcabbage/flipcards/internal/httpapi"
	"github.com/stupidcabbage/flipcards/internal/postgres"
	"github.com/stupidcabbage/flipcards/internal/study"
	"github.com/stupidcabbage/flipcards/internal/yandex"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	studyKey, ingestKey, dsn := os.Getenv("STUDY_TOKEN"), os.Getenv("INGEST_TOKEN"), os.Getenv("DATABASE_URL")
	if len(studyKey) < 24 || len(ingestKey) < 24 || studyKey == ingestKey || dsn == "" {
		return errors.New("set DATABASE_URL and two distinct tokens of at least 24 characters")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := postgres.Open(ctx, dsn)
	if err != nil {
		return errors.New("could not connect to PostgreSQL")
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		return err
	}
	app := study.Service{Store: db, Now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }}
	if key := os.Getenv("YANDEX_DICTIONARY_KEY"); key != "" {
		app.Dictionary = yandex.Dictionary{Key: key, Client: &http.Client{Timeout: 5 * time.Second}}
	}
	server := &http.Server{Addr: ":8080", Handler: httpapi.New(app, studyKey, ingestKey), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 12 * time.Second, IdleTimeout: 60 * time.Second}
	stop, cleanup := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cleanup()
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	select {
	case err := <-done:
		return err
	case <-stop.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}
