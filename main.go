package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	dsn  = "postgres://demo:demo@localhost:5433/demo?sslmode=disable&application_name=pool_demo"
	addr = ":8080"
)

func main() {
	ctx := context.Background()

	// "no pool" — same *sql.DB, but configured so every returned connection
	// is closed immediately. Next query has to open a fresh one.
	nopool, err := sql.Open("pgx", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer nopool.Close()
	// nopool.SetMaxIdleConns(0)

	// "pool" — keep connections warm and reuse them.
	pool, err := sql.Open("pgx", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	poolSize := 20
	if v := os.Getenv("POOL_SIZE"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			poolSize = n
		}
	}
	pool.SetMaxOpenConns(poolSize)
	pool.SetMaxIdleConns(poolSize)
	pool.SetConnMaxLifetime(time.Hour)
	log.Printf("pool size = %d", poolSize)

	if err := pool.PingContext(ctx); err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /nopool", handle(nopool))
	mux.HandleFunc("GET /pool", handle(pool))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})

	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("listening on %s", addr)
		log.Println("  GET /nopool  - MaxIdleConns=0, fresh handshake per query")
		log.Println("  GET /pool    - reused, MaxOpenConns/MaxIdleConns=20")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	log.Println("shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutCtx)
}

func handle(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var n int
		if err := db.QueryRowContext(r.Context(), "SELECT 1").Scan(&n); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]int{"result": n})
	}
}
