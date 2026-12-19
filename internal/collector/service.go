package collector

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
	"github.com/Sc4rlxrd/datacollector-go/internal/scraper"
)

type Service struct {
	scrapers []scraper.Scraper
	timeout  time.Duration
	loc      *time.Location
}

func NewService(scrapers []scraper.Scraper, timeout time.Duration) (*Service, error) {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		return nil, fmt.Errorf("carregando fuso: %w", err)
	}
	return &Service{scrapers: scrapers, timeout: timeout, loc: loc}, nil
}

func (s *Service) Capture(ctx context.Context, rawURL string) (domain.Product, error) {
	u, err := parseURL(rawURL)
	if err != nil {
		return domain.Product{}, err
	}

	var sc scraper.Scraper
	for _, candidate := range s.scrapers {
		if candidate.Supports(u) {
			sc = candidate
			break
		}
	}
	if sc == nil {
		return domain.Product{}, domain.NewError(domain.ErrInvalidURL, "", rawURL,
			"Nenhum scraper disponível para o domínio: "+u.Hostname(), nil)
	}

	cctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()

	got, err := sc.Scrape(cctx, rawURL)
	if err != nil {
		var ce *domain.CollectionError
		if errors.As(err, &ce) {
			return domain.Product{}, err // preserva ANTI_BOT_BLOCKED etc.
		}
		return domain.Product{}, domain.NewError(domain.ErrUnknown, sc.Store(), rawURL,
			"Erro não classificado durante a coleta da loja "+string(sc.Store()), err)
	}

	return domain.Product{
		Store:          sc.Store(),
		Model:          got.Model,
		Price:          got.Price,
		CollectionDate: time.Now().In(s.loc),
		URL:            storageURL(sc.Store(), rawURL),
	}, nil
}

func parseURL(raw string) (*url.URL, error) {
	invalid := func(msg string, cause error) error {
		return domain.NewError(domain.ErrInvalidURL, "", raw, msg, cause)
	}
	if strings.TrimSpace(raw) == "" {
		return nil, invalid("A URL não pode estar vazia", nil)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, invalid("URL inválida: "+raw, err)
	}
	if s := strings.ToLower(u.Scheme); s != "http" && s != "https" {
		return nil, invalid("Protocolo não suportado: "+u.Scheme, nil)
	}
	if u.Hostname() == "" {
		return nil, invalid("URL sem domínio válido: "+raw, nil)
	}
	if u.User != nil {
		return nil, invalid("URLs contendo usuário ou senha não são permitidas", nil)
	}
	if p := u.Port(); p != "" && p != "80" && p != "443" {
		return nil, invalid("Porta não permitida na URL: "+p, nil)
	}
	return u, nil
}

// storageURL: OLX perde query+fragmento (tracking gigante); as demais só o fragmento.
func storageURL(store domain.Store, raw string) string {
	s, _, _ := strings.Cut(raw, "#")
	if store == domain.StoreOLX {
		s, _, _ = strings.Cut(s, "?")
	}
	return s
}
