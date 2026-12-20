package scraper

import (
	"context"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
	"github.com/Sc4rlxrd/datacollector-go/internal/price"
)

const terabyteAttempts = 2

var terabyteRetryWait = 6 * time.Second

var (
	// Texto da página já sem acento e em minúsculas: "por: r$ 1.699,99 ... a vista".
	terabyteCashRe  = regexp.MustCompile(`(?i)por:\s*R\$\s*([0-9.]+,[0-9]{2}).*?a\s+vista`)
	terabyteMoneyRe = regexp.MustCompile(`R\$\s*([0-9.]+,[0-9]{2})`)
)

type Terabyte struct{ fetcher Fetcher }

func NewTerabyte(f Fetcher) *Terabyte { return &Terabyte{fetcher: f} }

func (t *Terabyte) Store() domain.Store      { return domain.StoreTerabyte }
func (t *Terabyte) Supports(u *url.URL) bool { return hostMatches(u, "terabyteshop.com.br") }

// Scrape tenta de novo uma vez quando cai na verificação do Cloudflare,
func (t *Terabyte) Scrape(ctx context.Context, rawURL string) (Scraped, error) {
	for attempt := 1; ; attempt++ {
		got, err := t.scrapeOnce(ctx, rawURL)
		if err == nil || domain.TypeOf(err) != domain.ErrAntiBot || attempt >= terabyteAttempts {
			return got, err
		}
		select {
		case <-time.After(terabyteRetryWait):
		case <-ctx.Done():
			return Scraped{}, ctx.Err()
		}
	}
}

func (t *Terabyte) scrapeOnce(ctx context.Context, rawURL string) (Scraped, error) {
	doc, finalURL, err := t.fetcher.Fetch(ctx, domain.StoreTerabyte, rawURL)
	if err != nil {
		return Scraped{}, err
	}

	jsonName := terabyteJSONLDName(doc)          // antes de remover os <script>
	doc.Find("script, style, noscript").Remove() // o texto da página não deve incluir código

	if err := t.validate(doc, finalURL, rawURL); err != nil {
		return Scraped{}, err
	}

	model := firstNonBlank(
		firstText(doc, "h1"),
		firstAttr(doc, "content", `meta[property="og:title"]`),
		jsonName,
	)
	if model == "" {
		return Scraped{}, domain.NewError(domain.ErrSelectorChanged, domain.StoreTerabyte, rawURL,
			"Nome do produto não encontrado na página", nil)
	}

	rawPrice := terabytePrice(doc)
	if rawPrice == "" {
		return Scraped{}, domain.NewError(domain.ErrPriceNotFound, domain.StoreTerabyte, rawURL,
			"Preço não encontrado na página", nil)
	}

	cents, err := price.Parse(rawPrice)
	if err != nil {
		return Scraped{}, domain.NewError(domain.ErrPriceNotFound, domain.StoreTerabyte, rawURL,
			"Preço inválido ou não utilizável: "+rawPrice, err)
	}
	return Scraped{Model: model, Price: cents}, nil
}

// terabytePrice: 1) #valVista (preço à vista, visto no HTML real), 2) texto "por: R$ X ... à vista"
// (regra do scraper Java), 3) meta tags de preço.
func terabytePrice(doc *goquery.Document) string {
	if p := terabyteMoney(firstText(doc, "#valVista", "p.val-prod.valVista")); p != "" {
		return p
	}
	body := fold(doc.Find("body").Text())
	if m := terabyteCashRe.FindStringSubmatch(body); m != nil {
		return m[1]
	}
	return firstAttr(doc, "content",
		`meta[itemprop="price"]`,
		`meta[property="product:price:amount"]`,
		`meta[property="og:price:amount"]`,
	)
}

// terabyteMoney extrai só o valor "R$ 1.234,56", ignorando "20% OFF" e afins que o Parse somaria aos dígitos.
func terabyteMoney(text string) string {
	if m := terabyteMoneyRe.FindStringSubmatch(normalizeSpaces(text)); m != nil {
		return m[1]
	}
	return ""
}

func terabyteJSONLDName(doc *goquery.Document) string {
	name := ""
	doc.Find(`script[type="application/ld+json"]`).EachWithBreak(func(_ int, s *goquery.Selection) bool {
		v, ok := decodeJSON(s.Text())
		if !ok {
			return true
		}
		if p := asProduct(v); p != nil {
			name = str(p["name"])
			return name == ""
		}
		return true
	})
	return name
}

func (t *Terabyte) validate(doc *goquery.Document, finalURL *url.URL, rawURL string) error {
	u := ""
	if finalURL != nil {
		u = strings.ToLower(finalURL.String())
	}
	title := fold(doc.Find("title").First().Text())
	body := fold(doc.Find("body").Text())

	if containsAny(u, "/challenge", "/verify/", "cf_chl") ||
		containsAny(title, "just a moment", "access denied", "verify you are human", "verifique se voce e humano", "attention required") ||
		containsAny(body, "verify you are human", "verifique se voce e humano", "you have been blocked", "seu acesso foi bloqueado", "acesso temporariamente bloqueado") {
		return domain.NewError(domain.ErrAntiBot, domain.StoreTerabyte, rawURL,
			"TerabyteShop retornou uma página de bloqueio ou verificação", nil)
	}
	if containsAny(title, "produto nao encontrado", "pagina nao encontrada") ||
		containsAny(body, "produto nao encontrado", "produto inexistente") {
		return domain.NewError(domain.ErrProductNotFound, domain.StoreTerabyte, rawURL,
			"Produto da TerabyteShop não encontrado", nil)
	}
	return nil
}
