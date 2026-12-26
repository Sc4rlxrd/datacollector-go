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

const olxProductPage = `
<html>
<head>
	<script type="application/ld+json">
	{
		"@context": "https://schema.org",
		"@graph": [
			{
				"@type": "Product",
				"name": "Volkswagen Gol Geração III Power 1.6",
				"offers": {
					"@type": "Offer",
					"price": "16900.00"
				}
			}
		]
	}
	</script>
</head>
<body>
	<h1>Volkswagen Gol</h1>
</body>
</html>
`

const olxAdViewPage = `
<html>
<head>
	<script id="__ADVIEW_STATE__" type="application/json">
	{
		"mutations": [],
		"queries": [
			{
				"state": {
					"data": {
						"subject": "Volkswagen Gol Geração III Power 1.6 MI Total Flex Mec. 4P 2005",
						"priceLabel": "Preço",
						"priceValue": "R$ 16.900",
						"price": "R$ 16.900"
					},
					"status": "success"
				},
				"queryKey": ["ad", 1558369184]
			}
		]
	}
	</script>
</head>
<body></body>
</html>
`

type olxTestFetcher struct {
	html   string
	err    error
	calls  int
	store  domain.Store
	rawURL string
}

func (f *olxTestFetcher) Fetch(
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

func TestOLX_Scrape(t *testing.T) {
	tests := []struct {
		name      string
		html      string
		wantModel string
		wantPrice price.Cents
		wantErr   domain.ErrorType
	}{
		{
			name:      "extrai produto e preço do JSON-LD",
			html:      olxProductPage,
			wantModel: "Volkswagen Gol Geração III Power 1.6",
			wantPrice: 1690000,
		},
		{
			name:      "extrai nome e preço do ADVIEW",
			html:      olxAdViewPage,
			wantModel: "Volkswagen Gol Geração III Power 1.6 MI Total Flex Mec. 4P 2005",
			wantPrice: 1690000,
		},
		{
			name: "usa price como fallback do priceValue",
			html: strings.Replace(
				olxAdViewPage,
				`"priceValue": "R$ 16.900",`,
				`"priceValue": "",`,
				1,
			),
			wantModel: "Volkswagen Gol Geração III Power 1.6 MI Total Flex Mec. 4P 2005",
			wantPrice: 1690000,
		},
		{
			name:      "prioriza ADVIEW sobre JSON-LD",
			html:      olxAdViewPage + olxProductPage,
			wantModel: "Volkswagen Gol Geração III Power 1.6 MI Total Flex Mec. 4P 2005",
			wantPrice: 1690000,
		},
		{
			name: "prioriza preço promocional quando ADVIEW não existe",
			html: olxProductPage +
				`<script>var data = {"discountedAdPriceValue": 15900.00};</script>`,
			wantModel: "Volkswagen Gol Geração III Power 1.6",
			wantPrice: 1590000,
		},
		{
			name: "procura Product dentro de objetos e arrays aninhados",
			html: `<html>
				<script type="application/ld+json">
				{
					"@context": "https://schema.org",
					"@graph": [
						{"@type": "WebSite", "name": "OLX"},
						{
							"itemListElement": [
								{
									"@type": "Product",
									"name": "Produto aninhado",
									"offers": [{"price": "2500.00"}]
								}
							]
						}
					]
				}
				</script>
			</html>`,
			wantModel: "Produto aninhado",
			wantPrice: 250000,
		},
		{
			name: "ignora JSON-LD inválido e continua procurando",
			html: `<html>
				<script type="application/ld+json">{ JSON inválido }</script>
				<script type="application/ld+json">
				{"@type":"Product","name":"Produto válido","offers":{"price":"1200.00"}}
				</script>
			</html>`,
			wantModel: "Produto válido",
			wantPrice: 120000,
		},
		{
			name: "usa JSON-LD quando ADVIEW contém JSON inválido",
			html: `<script id="__ADVIEW_STATE__" type="application/json">
				{ JSON inválido }
				</script>` + olxProductPage,
			wantModel: "Volkswagen Gol Geração III Power 1.6",
			wantPrice: 1690000,
		},
		{
			name:    "sem Product no JSON-LD",
			html:    `<script type="application/ld+json">{"@type":"WebSite"}</script>`,
			wantErr: domain.ErrSelectorChanged,
		},
		{
			name: "sem nome do produto",
			html: `<script type="application/ld+json">
				{"@type":"Product","offers":{"price":"100.00"}}
				</script>`,
			wantErr: domain.ErrSelectorChanged,
		},
		{
			name: "sem preço",
			html: `<script type="application/ld+json">
				{"@type":"Product","name":"Produto sem preço"}
				</script>`,
			wantErr: domain.ErrPriceNotFound,
		},
		{
			name: "preço inválido",
			html: `<script type="application/ld+json">
				{"@type":"Product","name":"Produto","offers":{"price":"preço inválido"}}
				</script>`,
			wantErr: domain.ErrPriceNotFound,
		},
		{
			name:    "anúncio indisponível",
			html:    `<html><body>Este anúncio não está mais disponível</body></html>`,
			wantErr: domain.ErrProductNotFound,
		},
		{
			name:    "bloqueio Cloudflare",
			html:    `<html><title>Just a moment...</title><body>Cloudflare Ray ID</body></html>`,
			wantErr: domain.ErrAntiBot,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fetcher := &olxTestFetcher{html: tt.html}
			olx := NewOLX(fetcher)

			got, err := olx.Scrape(
				context.Background(),
				"https://rj.olx.com.br/anuncio",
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

			if fetcher.store != domain.StoreOLX {
				t.Errorf("Store = %q, want %q", fetcher.store, domain.StoreOLX)
			}

			if fetcher.calls != 1 {
				t.Errorf("chamadas ao Fetcher = %d, want 1", fetcher.calls)
			}
		})
	}
}

func TestOLX_FetcherError(t *testing.T) {
	fetchErr := domain.NewError(
		domain.ErrAntiBot,
		domain.StoreOLX,
		"https://rj.olx.com.br/anuncio",
		"acesso bloqueado",
		nil,
	)

	fetcher := &olxTestFetcher{err: fetchErr}
	olx := NewOLX(fetcher)

	_, err := olx.Scrape(
		context.Background(),
		"https://rj.olx.com.br/anuncio",
	)

	if err == nil {
		t.Fatal("esperava erro do Fetcher")
	}

	if domain.TypeOf(err) != domain.ErrAntiBot {
		t.Fatalf("tipo do erro = %s, want %s",
			domain.TypeOf(err), domain.ErrAntiBot)
	}
}

func TestOLX_CleanURL(t *testing.T) {
	got, err := cleanOLXURL(
		"https://rj.olx.com.br/anuncio?utm_source=test&id=123#detalhes",
	)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}

	want := "https://rj.olx.com.br/anuncio"
	if got != want {
		t.Errorf("URL = %q, want %q", got, want)
	}
}

func TestOLX_InvalidURL(t *testing.T) {
	tests := []string{
		"",
		"ftp://rj.olx.com.br/anuncio",
		"https:///anuncio",
		"não é uma URL",
	}

	for _, rawURL := range tests {
		t.Run(rawURL, func(t *testing.T) {
			olx := NewOLX(&olxTestFetcher{html: olxProductPage})

			_, err := olx.Scrape(context.Background(), rawURL)
			if domain.TypeOf(err) != domain.ErrInvalidURL {
				t.Fatalf("tipo do erro = %s, want %s",
					domain.TypeOf(err), domain.ErrInvalidURL)
			}
		})
	}
}

func TestOLX_SendsCleanURLToFetcher(t *testing.T) {
	fetcher := &olxTestFetcher{html: olxProductPage}
	olx := NewOLX(fetcher)

	_, err := olx.Scrape(
		context.Background(),
		"https://rj.olx.com.br/anuncio?tracking=123#detalhes",
	)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}

	want := "https://rj.olx.com.br/anuncio"
	if fetcher.rawURL != want {
		t.Errorf("URL enviada = %q, want %q", fetcher.rawURL, want)
	}
}

func TestOLX_Supports(t *testing.T) {
	olx := NewOLX(&olxTestFetcher{})

	tests := map[string]bool{
		"https://olx.com.br/anuncio":          true,
		"https://www.olx.com.br/anuncio":      true,
		"https://rj.olx.com.br/anuncio":       true,
		"https://sp.olx.com.br/anuncio":       true,
		"https://OLX.COM.BR/anuncio":          true,
		"https://olx.com.br.evil.com/anuncio": false,
		"https://notolx.com.br/anuncio":       false,
		"https://example.com/anuncio":         false,
	}

	for raw, want := range tests {
		t.Run(raw, func(t *testing.T) {
			u, err := url.Parse(raw)
			if err != nil {
				t.Fatal(err)
			}

			if got := olx.Supports(u); got != want {
				t.Errorf("Supports(%q) = %v, want %v", raw, got, want)
			}
		})
	}
}

func TestOLX_Normalize(t *testing.T) {
	got := olxNormalize(" ANÚNCIO NÃO DISPONÍVEL ")
	want := "anuncio nao disponivel"

	if got != want {
		t.Errorf("olxNormalize() = %q, want %q", got, want)
	}
}

func TestOLX_FetcherTransportError(t *testing.T) {
	fetcher := &olxTestFetcher{
		err: errors.New("falha de conexão"),
	}

	olx := NewOLX(fetcher)

	_, err := olx.Scrape(
		context.Background(),
		"https://rj.olx.com.br/anuncio",
	)

	if err == nil {
		t.Fatal("esperava erro do Fetcher")
	}
}
