package collector

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
)

type Repository interface {
	Save(ctx context.Context, p domain.Product) error
	FindAll(ctx context.Context) ([]domain.Product, error)
}

type MemoryRepo struct {
	mu    sync.Mutex
	items []domain.Product
}

func (m *MemoryRepo) Save(_ context.Context, p domain.Product) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p.ID = int64(len(m.items) + 1)
	m.items = append(m.items, p)
	return nil
}

func (m *MemoryRepo) FindAll(context.Context) ([]domain.Product, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]domain.Product(nil), m.items...), nil
}

type Config struct {
	URLsFile   string
	OutputFile string
	Delay      time.Duration
}

type Runner struct {
	cfg  Config
	svc  *Service
	repo Repository
	log  *slog.Logger
}

func NewRunner(cfg Config, svc *Service, repo Repository, log *slog.Logger) *Runner {
	return &Runner{cfg: cfg, svc: svc, repo: repo, log: log}
}

func (r *Runner) Run(ctx context.Context) error {
	urls, err := loadURLs(r.cfg.URLsFile)
	if err != nil {
		return err
	}
	r.log.Info("iniciando rodada de coleta", "urls", len(urls))

	var ok, failed int
	failures := map[domain.ErrorType]int{}

	for i, u := range urls {
		r.log.Info("processando URL", "n", i+1, "total", len(urls), "url", u)

		if err := r.collectOne(ctx, u); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			failed++
			failures[domain.TypeOf(err)]++
			r.logFailure(err, u)
		} else {
			ok++
		}

		if i < len(urls)-1 && r.cfg.Delay > 0 {
			select {
			case <-time.After(r.cfg.Delay):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}

	if ok == 0 {
		r.log.Warn("resumo das falhas da coleta", "falhas", failures)
		return errors.New("nenhum produto foi coletado com sucesso")
	}

	all, err := r.repo.FindAll(ctx)
	if err != nil {
		return fmt.Errorf("lendo histórico: %w", err)
	}
	if err := exportJSON(r.cfg.OutputFile, all); err != nil {
		return fmt.Errorf("exportando JSON: %w", err)
	}

	if failed > 0 {
		r.log.Warn("coleta concluída parcialmente", "sucessos", ok, "falhas", failed)
		r.log.Warn("resumo das falhas da coleta", "falhas", failures)
	} else {
		r.log.Info("coleta concluída com sucesso", "produtos", ok)
	}
	r.log.Info("JSON atualizado", "arquivo", r.cfg.OutputFile)
	return nil
}

func (r *Runner) collectOne(ctx context.Context, rawURL string) error {
	p, err := r.svc.Capture(ctx, rawURL)
	if err != nil {
		return err
	}
	if err := r.repo.Save(ctx, p); err != nil {
		return domain.NewError(domain.ErrUnknown, p.Store, rawURL, "falha ao salvar o produto"+err.Error(), err)
	}
	r.log.Info("produto salvo", "store", p.Store, "model", p.Model, "price", p.Price.String())
	return nil
}

func (r *Runner) logFailure(err error, fallbackURL string) {
	var ce *domain.CollectionError
	if errors.As(err, &ce) {
		url := ce.URL
		if url == "" {
			url = fallbackURL
		}
		r.log.Error("falha na coleta", "store", ce.StoreName(), "errorType", ce.Type, "url", url, "message", ce.Msg)
		r.log.Debug("detalhes da falha", "url", url, "err", ce.Err)
		return
	}
	r.log.Error("falha inesperada", "errorType", domain.ErrUnknown, "url", fallbackURL, "message", err.Error())
}

func loadURLs(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("arquivo de URLs não encontrado: %w", err)
	}
	defer f.Close()

	var urls []string
	seen := map[string]struct{}{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20) // URLs longas (OLX)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if _, dup := seen[line]; dup {
			continue
		}
		seen[line] = struct{}{}
		urls = append(urls, line)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(urls) == 0 {
		return nil, fmt.Errorf("nenhuma URL válida encontrada em: %s", path)
	}
	return urls, nil
}

// exportJSON escreve em arquivo temporário no mesmo diretório e faz rename atômico.
func exportJSON(path string, products []domain.Product) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(abs)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if products == nil {
		products = []domain.Product{}
	}

	tmp, err := os.CreateTemp(dir, "precos-*.json.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op depois do rename

	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	if err := enc.Encode(products); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), abs)
}
