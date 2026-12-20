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

func TestBoaDica_Scrape(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantModel string
		wantPrice price.Cents
		wantErr   domain.ErrorType
	}{
		{
			name:      "nome e meta itemprop",
			body:      `<html><body><div class="nome-produto">Placa de Vídeo RTX 4060</div><meta itemprop="price" content="1899.90"></body></html>`,
			wantModel: "Placa de Vídeo RTX 4060",
			wantPrice: 189990,
		},
		{
			name:      "nome pelo título e preço em itemprop",
			body:      `<html><head><title>BoaDica - SSD Kingston 480GB</title></head><body><span itemprop="price">R$ 249,90</span></body></html>`,
			wantModel: "SSD Kingston 480GB",
			wantPrice: 24990,
		},
		{
			name:      "nome pela URL e preço no texto",
			body:      `<html><head><title>BoaDica</title></head><body><div class="nome-produto">Informações do Produto</div><p>a partir de R$ 99,90 em 3 lojas</p></body></html>`,
			wantModel: "TESTE",
			wantPrice: 9990,
		},
		{
			name:    "sem preço",
			body:    `<html><body><div class="nome-produto">Fonte 650W</div></body></html>`,
			wantErr: domain.ErrPriceNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			got, err := NewBoaDica(NewHTTPFetcher(http.DefaultClient)).Scrape(ctx, serve(t, 200, tt.body))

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

func TestBoaDica_Supports(t *testing.T) {
	b := NewBoaDica(NewHTTPFetcher(http.DefaultClient))
	tests := map[string]bool{
		"https://www.boadica.com.br/produtos/p123": true,
		"https://boadica.com.br/produtos/p123":     true,
		"https://boadica.com.br.evil.com/x":        false,
	}
	for raw, want := range tests {
		u, _ := url.Parse(raw)
		if got := b.Supports(u); got != want {
			t.Errorf("Supports(%q) = %v, want %v", raw, got, want)
		}
	}
}
