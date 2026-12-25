package scraper

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"

	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
	"github.com/Sc4rlxrd/datacollector-go/internal/price"
)

const mercadoLivreProductPage = `
<html>
<head>
	<meta property="og:title" content="Memória RAM Samsung 16GB">
	<meta itemprop="price" content="142.49">
	<meta property="product:price:amount" content="149.99">
</head>
<body>
	<h1 class="ui-pdp-title">
		Memória RAM 16GB 1 Samsung M393B2G70BH0-CK0Q9 Servidor
	</h1>
</body>
</html>
`

type mercadoLivreTestFetcher struct {
	html   string
	err    error
	calls  int
	store  domain.Store
	rawURL string
}

func (f *mercadoLivreTestFetcher) Fetch(
	_ context.Context,
	store domain.Store,
	rawURL string,
) (*goquery.Document, *url.URL, error) {
	f.calls++
	f.store = store
	f.rawURL = rawURL

	if f.err != nil {
		return nil, nil, f.err
	}

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(f.html))
	if err != nil {
		return nil, nil, err
	}

	u, _ := url.Parse(rawURL)
	return doc, u, nil
}

func TestMercadoLivre_Scrape(t *testing.T) {
	tests := []struct {
		name      string
		html      string
		wantModel string
		wantPrice price.Cents
		wantErr   domain.ErrorType
	}{
		{
			name:      "extrai título e preço principal pelos metadados",
			html:      mercadoLivreProductPage,
			wantModel: "Memória RAM 16GB 1 Samsung M393B2G70BH0-CK0Q9 Servidor",
			wantPrice: 14249,
		},
		{
			name: "usa og:title como fallback do título",
			html: `
					<html>
					<head>
						<meta property="og:title" content="Produto pelo Open Graph">
						<meta itemprop="price" content="120.50">
					</head>
					<body>
						<div>Conteúdo da página do produto</div>
					</body>
					</html>
				`,
			wantModel: "Produto pelo Open Graph",
			wantPrice: 12050,
		},
		{
			name: "usa product price como fallback",
			html: `
				<html>
				<head>
					<meta property="product:price:amount" content="89.90">
				</head>
				<body>
					<h1>Produto de teste</h1>
				</body>
				</html>
			`,
			wantModel: "Produto de teste",
			wantPrice: 8990,
		},
		{
			name: "extrai preço pelos componentes visuais",
			html: `
				<html>
				<body>
					<h1>Produto visual</h1>
					<div class="ui-pdp-price__main-container">
						<span class="andes-money-amount__fraction">149</span>
						<span class="andes-money-amount__cents">99</span>
					</div>
				</body>
				</html>
			`,
			wantModel: "Produto visual",
			wantPrice: 14999,
		},
		{
			name: "extrai preço visual sem centavos",
			html: `
				<html>
				<body>
					<h1>Produto visual</h1>
					<div class="ui-pdp-price__main-container">
						<span class="andes-money-amount__fraction">149</span>
					</div>
				</body>
				</html>
			`,
			wantModel: "Produto visual",
			wantPrice: 14900,
		},
		{
			name:    "página de verificação de conta",
			html:    `<html><body><p>Olá! Para continuar, acesse sua conta</p></body></html>`,
			wantErr: domain.ErrAntiBot,
		},
		{
			name: "página de tráfego suspeito",
			html: `
				<html>
				<head>
					<script>var app = "suspicious-traffic-frontend";</script>
				</head>
				<body>Verificação de segurança</body>
				</html>
			`,
			wantErr: domain.ErrAntiBot,
		},
		{
			name:    "captcha",
			html:    `<html><body>Verifique que você é humano</body></html>`,
			wantErr: domain.ErrAntiBot,
		},
		{
			name:    "página de erro do Mercado Livre",
			html:    `<html><body>Hubo un error accediendo a esta pagina. Ir a la página principal</body></html>`,
			wantErr: domain.ErrUnknown,
		},
		{
			name:    "página vazia",
			html:    `<html><body> </body></html>`,
			wantErr: domain.ErrUnknown,
		},
		{
			name: "sem título",
			html: `
				<html>
				<head><meta itemprop="price" content="100.00"></head>
				<body><p>Produto sem título</p></body>
				</html>
			`,
			wantErr: domain.ErrSelectorChanged,
		},
		{
			name: "sem preço",
			html: `
				<html>
				<body><h1>Produto sem preço</h1></body>
				</html>
			`,
			wantErr: domain.ErrPriceNotFound,
		},
		{
			name: "preço inválido",
			html: `
				<html>
				<head><meta itemprop="price" content="preço inválido"></head>
				<body><h1>Produto com preço inválido</h1></body>
				</html>
			`,
			wantErr: domain.ErrPriceNotFound,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fetcher := &mercadoLivreTestFetcher{html: tt.html}
			scraper := NewMercadoLivre(fetcher)

			got, err := scraper.Scrape(
				context.Background(),
				"https://www.mercadolivre.com.br/produto/p/MLB12562742",
			)

			if tt.wantErr != "" {
				if err == nil {
					t.Fatal("esperava erro, mas recebeu nil")
				}

				if got := domain.TypeOf(err); got != tt.wantErr {
					t.Fatalf("tipo do erro = %s, want %s", got, tt.wantErr)
				}
				return
			}

			if err != nil {
				t.Fatalf("erro inesperado: %v", err)
			}

			if got.Model != tt.wantModel {
				t.Errorf("Model = %q, want %q", got.Model, tt.wantModel)
			}

			if got.Price != tt.wantPrice {
				t.Errorf("Price = %d, want %d", got.Price, tt.wantPrice)
			}

			if fetcher.store != domain.StoreMercadoLivre {
				t.Errorf("Store = %q, want %q", fetcher.store, domain.StoreMercadoLivre)
			}

			if fetcher.calls != 1 {
				t.Errorf("chamadas ao Fetcher = %d, want 1", fetcher.calls)
			}
		})
	}
}

func TestMercadoLivre_FetcherError(t *testing.T) {
	fetchErr := domain.NewError(
		domain.ErrAntiBot,
		domain.StoreMercadoLivre,
		"https://www.mercadolivre.com.br/produto",
		"acesso bloqueado",
		nil,
	)

	fetcher := &mercadoLivreTestFetcher{err: fetchErr}
	scraper := NewMercadoLivre(fetcher)

	_, err := scraper.Scrape(
		context.Background(),
		"https://www.mercadolivre.com.br/produto",
	)

	if err == nil {
		t.Fatal("esperava erro do Fetcher")
	}

	if domain.TypeOf(err) != domain.ErrAntiBot {
		t.Fatalf(
			"tipo do erro = %s, want %s",
			domain.TypeOf(err),
			domain.ErrAntiBot,
		)
	}
}

func TestMercadoLivre_PreservesQueryString(t *testing.T) {
	rawURL := "https://www.mercadolivre.com.br/produto/p/MLB12562742?pdp_filters=item_id%3AMLB5565130313"

	fetcher := &mercadoLivreTestFetcher{html: mercadoLivreProductPage}
	scraper := NewMercadoLivre(fetcher)

	_, err := scraper.Scrape(context.Background(), rawURL)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}

	if fetcher.rawURL != rawURL {
		t.Errorf("URL enviada = %q, want %q", fetcher.rawURL, rawURL)
	}
}

func TestMercadoLivre_InvalidURL(t *testing.T) {
	tests := []string{
		"",
		"ftp://www.mercadolivre.com.br/produto",
		"https:///produto",
		"não é uma URL",
		"https://example.com/produto",
	}

	for _, rawURL := range tests {
		t.Run(rawURL, func(t *testing.T) {
			fetcher := &mercadoLivreTestFetcher{html: mercadoLivreProductPage}
			scraper := NewMercadoLivre(fetcher)

			_, err := scraper.Scrape(context.Background(), rawURL)

			if domain.TypeOf(err) != domain.ErrInvalidURL {
				t.Fatalf(
					"tipo do erro = %s, want %s",
					domain.TypeOf(err),
					domain.ErrInvalidURL,
				)
			}

			if fetcher.calls != 0 {
				t.Errorf("Fetcher foi chamado para URL inválida")
			}
		})
	}
}

func TestMercadoLivre_Supports(t *testing.T) {
	scraper := NewMercadoLivre(&mercadoLivreTestFetcher{})

	tests := map[string]bool{
		"https://mercadolivre.com.br/produto":          true,
		"https://www.mercadolivre.com.br/produto":      true,
		"https://mercadolivre.com/produto":             true,
		"https://www.mercadolivre.com/produto":         true,
		"https://produto.mercadolivre.com.br/MLB-123":  true,
		"https://MERCADOLIVRE.COM.BR/produto":          true,
		"https://mercadolivre.com.br.evil.com/produto": false,
		"https://notmercadolivre.com.br/produto":       false,
		"https://example.com/produto":                  false,
	}

	for rawURL, want := range tests {
		t.Run(rawURL, func(t *testing.T) {
			u, err := url.Parse(rawURL)
			if err != nil {
				t.Fatal(err)
			}

			if got := scraper.Supports(u); got != want {
				t.Errorf("Supports(%q) = %v, want %v", rawURL, got, want)
			}
		})
	}
}

func TestMercadoLivre_AccountVerificationURL(t *testing.T) {
	fetcher := &mercadoLivreTestFetcher{
		html: `<html><body>Olá!</body></html>`,
	}

	// Simula a página final de verificação retornada pelo navegador.
	// O Fetcher de teste normal retorna a URL original, então validamos
	// diretamente a função de classificação.
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(fetcher.html))
	if err != nil {
		t.Fatal(err)
	}

	finalURL, _ := url.Parse("https://www.mercadolivre.com.br/gz/account-verification")

	err = validateMercadoLivreContent(
		doc,
		fetcher.html,
		finalURL,
		"https://www.mercadolivre.com.br/produto",
	)

	if err == nil {
		t.Fatal("esperava erro de verificação de conta")
	}

	if domain.TypeOf(err) != domain.ErrAntiBot {
		t.Fatalf("tipo do erro = %s, want %s", domain.TypeOf(err), domain.ErrAntiBot)
	}
}

func TestMercadoLivre_TransportError(t *testing.T) {
	fetcher := &mercadoLivreTestFetcher{
		err: errors.New("falha de conexão"),
	}

	scraper := NewMercadoLivre(fetcher)

	_, err := scraper.Scrape(
		context.Background(),
		"https://www.mercadolivre.com.br/produto",
	)

	if err == nil {
		t.Fatal("esperava erro do Fetcher")
	}
}
