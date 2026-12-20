package scraper

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
	"github.com/Sc4rlxrd/datacollector-go/internal/price"
)

func serve(t *testing.T, status int, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/produto/123/teste"
}

func TestKabum_Scrape(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		wantModel string
		wantPrice price.Cents
		wantErr   domain.ErrorType // vazio = sucesso esperado
	}{
		{
			name:   "JSON-LD em estoque",
			status: 200,
			body: `<html><head><title>SSD</title>
<script type="application/ld+json">{"@type":"Product","name":"SSD Kingston 480GB","offers":{"price":249.9,"availability":"https://schema.org/InStock"}}</script>
</head><body></body></html>`,
			wantModel: "SSD Kingston 480GB",
			wantPrice: 24990,
		},
		{
			name:   "JSON-LD esgotado",
			status: 200,
			body: `<html><head><title>SSD</title>
<script type="application/ld+json">{"@type":"Product","name":"SSD Kingston 480GB","offers":{"price":249.9,"availability":"https://schema.org/OutOfStock"}}</script>
</head><body></body></html>`,
			wantErr: domain.ErrOutOfStock,
		},
		{
			name:   "NEXT_DATA com desconto",
			status: 200,
			body: `<html><head><title>GPU</title>
<script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"product":{"title":"Placa de Vídeo RTX","price":3000,"prices":{"priceWithDiscount":2799.99},"available":true}}}}</script>
</head><body></body></html>`,
			wantModel: "Placa de Vídeo RTX",
			wantPrice: 279999,
		},
		{
			name:      "fallback texto visível PIX",
			status:    200,
			body:      `<html><head><title>Mouse</title></head><body><h1>Mouse Gamer XYZ</h1><div>R$ 1.299,90 à vista no PIX</div></body></html>`,
			wantModel: "Mouse Gamer XYZ",
			wantPrice: 129990,
		},
		{
			name:    "Cloudflare no título",
			status:  200,
			body:    `<html><head><title>Just a moment...</title></head><body></body></html>`,
			wantErr: domain.ErrAntiBot,
		},
		{
			name:    "HTTP 403",
			status:  403,
			body:    `forbidden`,
			wantErr: domain.ErrAntiBot,
		},
		{
			name:    "HTTP 404",
			status:  404,
			body:    `not found`,
			wantErr: domain.ErrProductNotFound,
		},
		{
			name:    "título produto não encontrado",
			status:  200,
			body:    `<html><head><title>Produto não encontrado</title></head><body></body></html>`,
			wantErr: domain.ErrProductNotFound,
		},
		{
			name:    "página sem dados",
			status:  200,
			body:    `<html><head><title>KaBuM</title></head><body>nada aqui</body></html>`,
			wantErr: domain.ErrPriceNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := serve(t, tt.status, tt.body)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			got, err := NewKabum(http.DefaultClient).Scrape(ctx, target)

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

func TestKabum_Supports(t *testing.T) {
	k := NewKabum(http.DefaultClient)
	tests := map[string]bool{
		"https://www.kabum.com.br/produto/1":  true,
		"https://kabum.com.br/produto/1":      true,
		"https://evil-kabum.com.br/produto/1": false,
		"https://kabum.com.br.evil.com/x":     false,
	}
	for raw, want := range tests {
		target, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := k.Supports(target); got != want {
			t.Errorf("Supports(%q) = %v, want %v", raw, got, want)
		}
	}
}
