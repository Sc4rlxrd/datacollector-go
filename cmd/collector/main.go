package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
	_ "time/tzdata" // fuso embutido: a imagem alpine não traz zoneinfo

	"github.com/Sc4rlxrd/datacollector-go/internal/collector"
	"github.com/Sc4rlxrd/datacollector-go/internal/scraper"
)

func main() { os.Exit(run()) }

func run() int {
	var level slog.Level
	_ = level.UnmarshalText([]byte(env("COLLECTOR_LOG_LEVEL", "INFO")))
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	delayMs, err := strconv.ParseInt(env("COLLECTOR_DELAY_MS", "8000"), 10, 64)
	if err != nil || delayMs < 0 {
		log.Error("COLLECTOR_DELAY_MS inválido", "valor", os.Getenv("COLLECTOR_DELAY_MS"))
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client := &http.Client{Timeout: 30 * time.Second}
	svc, err := collector.NewService([]scraper.Scraper{
		scraper.NewKabum(client),
		scraper.NewAmazon(client),
		scraper.NewBoaDica(client),
	}, 60*time.Second)
	if err != nil {
		log.Error("iniciando serviço", "err", err)
		return 2
	}

	cfg := collector.Config{
		URLsFile:   env("COLLECTOR_URLS_FILE", "/app/urls.txt"),
		OutputFile: env("COLLECTOR_OUTPUT_FILE", "/app/data/precos.json"),
		Delay:      time.Duration(delayMs) * time.Millisecond,
	}

	if err := collector.NewRunner(cfg, svc, &collector.MemoryRepo{}, log).Run(ctx); err != nil {
		log.Error("rodada falhou", "err", err)
		return 1
	}
	return 0
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fmt.Sprint(def)
}
