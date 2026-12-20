package scraper

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
	"github.com/Sc4rlxrd/datacollector-go/internal/price"
)

func TestAmazon_Scrape(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		wantModel string
		wantPrice price.Cents
		wantErr   domain.ErrorType
	}{
		{
			name:   "título e preço pelos seletores",
			status: 200,
			body: `<html><body><span id="productTitle">  Echo Dot 5  </span>
<div id="corePrice_feature_div"><span class="a-price"><span class="a-offscreen">R$ 379,00</span></span></div></body></html>`,
			wantModel: "Echo Dot 5",
			wantPrice: 37900,
		},
		{
			name:      "fallback em meta tags",
			status:    200,
			body:      `<html><head><meta property="og:title" content="Kindle 11"><meta itemprop="price" content="499.00"></head><body></body></html>`,
			wantModel: "Kindle 11",
			wantPrice: 49900,
		},
		{
			name:    "página de captcha",
			status:  200,
			body:    `<html><head><title>Robot Check</title></head><body><form action="/errors/validateCaptcha"></form></body></html>`,
			wantErr: domain.ErrAntiBot,
		},
		{
			name:    "sem título",
			status:  200,
			body:    `<html><body>nada</body></html>`,
			wantErr: domain.ErrSelectorChanged,
		},
		{
			name:    "título sem preço",
			status:  200,
			body:    `<html><body><span id="productTitle">Produto X</span></body></html>`,
			wantErr: domain.ErrPriceNotFound,
		},
		{
			name:    "HTTP 503",
			status:  503,
			body:    `service unavailable`,
			wantErr: domain.ErrRateLimited,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			got, err := NewAmazon(NewHTTPFetcher(http.DefaultClient)).Scrape(ctx, serve(t, tt.status, tt.body))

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

func TestAmazon_Supports(t *testing.T) {
	a := NewAmazon(NewHTTPFetcher(http.DefaultClient))
	tests := map[string]bool{
		"https://www.amazon.com.br/dp/B0ABC": true,
		"https://amazon.com.br/dp/B0ABC":     true,
		"https://www.amazon.com/dp/B0ABC":    true,
		"https://amazon.com.br.evil.com/x":   false,
		"https://notamazon.com.br/x":         false,
	}
	for raw, want := range tests {
		u, _ := url.Parse(raw)
		if got := a.Supports(u); got != want {
			t.Errorf("Supports(%q) = %v, want %v", raw, got, want)
		}
	}
}
