package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
	_ "time/tzdata" // fuso embutido: a imagem alpine não traz zoneinfo

	"github.com/Sc4rlxrd/datacollector-go/internal/browser"
	"github.com/Sc4rlxrd/datacollector-go/internal/collector"
	"github.com/Sc4rlxrd/datacollector-go/internal/scraper"
	"github.com/Sc4rlxrd/datacollector-go/internal/storage"
)

func main() { os.Exit(run()) }

func run() int {
	var level slog.Level
	_ = level.UnmarshalText([]byte(env("COLLECTOR_LOG_LEVEL", "INFO")))
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(log)

	delayMs, err := strconv.ParseInt(env("COLLECTOR_DELAY_MS", "8000"), 10, 64)
	if err != nil || delayMs < 0 {
		log.Error("COLLECTOR_DELAY_MS inválido", "valor", os.Getenv("COLLECTOR_DELAY_MS"))
		return 2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	repo, err := storage.Open(env("COLLECTOR_DB_PATH", "/app/data/price-monitor.db"))
	if err != nil {
		log.Error("abrindo banco de dados", "err", err)
		return 2
	}
	defer repo.Close()

	client := &http.Client{Timeout: 30 * time.Second}

	chrome := browser.New()
	defer chrome.Close() // só faz algo se o navegador chegou a ser usado

	svc, err := collector.NewService([]scraper.Scraper{
		scraper.NewKabum(client),
		scraper.NewBoaDica(chrome),
		scraper.NewAmazon(chrome),
		scraper.NewTerabyte(chrome),
		scraper.NewOLX(chrome),
		scraper.NewMercadoLivre(chrome), // Mercado Livre exige login, mas o scraper ainda fica travando nessa parte o ideal e usar api oficial
	}, 90*time.Second) // folga para a primeira conexão com o navegador
	if err != nil {
		log.Error("iniciando serviço", "err", err)
		return 2
	}

	cfg := collector.Config{
		URLsFile:   env("COLLECTOR_URLS_FILE", "/app/urls.txt"),
		OutputFile: env("COLLECTOR_OUTPUT_FILE", "/app/data/precos.json"),
		Delay:      time.Duration(delayMs) * time.Millisecond,
	}

	if err := collector.NewRunner(cfg, svc, repo, log).Run(ctx); err != nil {
		log.Error("rodada falhou", "err", err)
		return 1
	}
	return 0
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
