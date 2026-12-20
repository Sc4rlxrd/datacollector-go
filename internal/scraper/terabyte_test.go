package scraper

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
	"github.com/Sc4rlxrd/datacollector-go/internal/price"
)

const (
	terabyteChallengePage = `<html><head><title>Just a moment...</title></head><body></body></html>`
	terabyteRealPage      = `<html><head><title>PC GAMER</title></head><body><h1>PC GAMER COMMANDER</h1>
<p id="valVista" class="val-prod valVista">R$ 24.679,99</p></body></html>`
)

func fastRetry(t *testing.T) {
	t.Helper()
	old := terabyteRetryWait
	terabyteRetryWait = time.Millisecond
	t.Cleanup(func() { terabyteRetryWait = old })
}

// seqFetcher devolve os corpos em sequência (o último se repete) e conta as chamadas.
type seqFetcher struct {
	bodies []string
	calls  int
}

func (s *seqFetcher) Fetch(_ context.Context, _ domain.Store, rawURL string) (*goquery.Document, *url.URL, error) {
	body := s.bodies[min(s.calls, len(s.bodies)-1)]
	s.calls++
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	u, _ := url.Parse(rawURL)
	return doc, u, nil
}

func TestTerabyte_Scrape(t *testing.T) {
	fastRetry(t)

	tests := []struct {
		name      string
		status    int
		body      string
		wantModel string
		wantPrice price.Cents
		wantErr   domain.ErrorType
	}{
		{
			name:      "preço à vista em #valVista",
			status:    200,
			body:      `<html><head><title>PC GAMER</title></head><body><h1>PC GAMER COMMANDER Ryzen 7</h1><p class="precode">De: <del>R$ 40.870,46</del> por:</p><p id="valVista" class="val-prod valVista">R$ 24.679,99</p><span id="valParc" class="valParc">R$ 29.035,28</span></body></html>`,
			wantModel: "PC GAMER COMMANDER Ryzen 7",
			wantPrice: 2467999,
		},
		{
			name:      "fallback no texto por: R$ ... à vista",
			status:    200,
			body:      `<html><head><title>Fonte</title></head><body><h1>Fonte 650W</h1><p>De: R$ 2.117,64 por: R$ 1.699,99 20% OFF à vista no PIX</p></body></html>`,
			wantModel: "Fonte 650W",
			wantPrice: 169999,
		},
		{
			name:      "fallback em meta de preço",
			status:    200,
			body:      `<html><head><title>Fonte</title><meta itemprop="price" content="999.90"></head><body><h1>Fonte 750W</h1></body></html>`,
			wantModel: "Fonte 750W",
			wantPrice: 99990,
		},
		{
			name:      "nome pelo JSON-LD",
			status:    200,
			body:      `<html><head><title>x</title><script type="application/ld+json">{"@type":"Product","name":"Gabinete Mid Tower"}</script></head><body><p id="valVista">R$ 349,90</p></body></html>`,
			wantModel: "Gabinete Mid Tower",
			wantPrice: 34990,
		},
		{
			name:    "verificação do Cloudflare",
			status:  200,
			body:    terabyteChallengePage,
			wantErr: domain.ErrAntiBot,
		},
		{
			name:    "HTTP 403",
			status:  403,
			body:    `forbidden`,
			wantErr: domain.ErrAntiBot,
		},
		{
			name:    "produto não encontrado",
			status:  200,
			body:    `<html><head><title>Produto não encontrado</title></head><body></body></html>`,
			wantErr: domain.ErrProductNotFound,
		},
		{
			name:    "sem preço",
			status:  200,
			body:    `<html><head><title>x</title></head><body><h1>Teclado</h1></body></html>`,
			wantErr: domain.ErrPriceNotFound,
		},
		{
			name:    "sem nome",
			status:  200,
			body:    `<html><head><title>x</title></head><body><p id="valVista">R$ 10,00</p></body></html>`,
			wantErr: domain.ErrSelectorChanged,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			got, err := NewTerabyte(NewHTTPFetcher(http.DefaultClient)).Scrape(ctx, serve(t, tt.status, tt.body))

			if tt.wantErr != "" {
				if domain.TypeOf(err) != tt.wantErr {
					t.Fatalf("erro = %v (tipo %s), want tipo %s", err, domain.TypeOf(err), tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("erro inesperado: %v", err)
			}
			if got.Model != tt.wantModel || got.Price != tt.wantPrice {
				t.Errorf("got %q / %d, want %q / %d", got.Model, got.Price, tt.wantModel, tt.wantPrice)
			}
		})
	}
}

func TestTerabyte_RetriesChallengeThenSucceeds(t *testing.T) {
	fastRetry(t)
	f := &seqFetcher{bodies: []string{terabyteChallengePage, terabyteRealPage}}

	got, err := NewTerabyte(f).Scrape(context.Background(), "https://www.terabyteshop.com.br/produto/1/x")
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if got.Price != 2467999 || f.calls != 2 {
		t.Errorf("preço=%d chamadas=%d, want 2467999 e 2", got.Price, f.calls)
	}
}

func TestTerabyte_GivesUpAfterAttempts(t *testing.T) {
	fastRetry(t)
	f := &seqFetcher{bodies: []string{terabyteChallengePage}}

	_, err := NewTerabyte(f).Scrape(context.Background(), "https://www.terabyteshop.com.br/produto/1/x")
	if domain.TypeOf(err) != domain.ErrAntiBot {
		t.Fatalf("tipo = %s, want %s", domain.TypeOf(err), domain.ErrAntiBot)
	}
	if f.calls != terabyteAttempts {
		t.Errorf("chamadas = %d, want %d", f.calls, terabyteAttempts)
	}
}

func TestTerabyte_Supports(t *testing.T) {
	tb := NewTerabyte(NewHTTPFetcher(http.DefaultClient))
	tests := map[string]bool{
		"https://www.terabyteshop.com.br/produto/1/x": true,
		"https://terabyteshop.com.br/produto/1/x":     true,
		"https://terabyteshop.com.br.evil.com/x":      false,
	}
	for raw, want := range tests {
		u, _ := url.Parse(raw)
		if got := tb.Supports(u); got != want {
			t.Errorf("Supports(%q) = %v, want %v", raw, got, want)
		}
	}
}
