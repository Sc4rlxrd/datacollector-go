package scraper

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"

	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
	"github.com/Sc4rlxrd/datacollector-go/internal/price"
)

var boaDicaPriceRe = regexp.MustCompile(`R\$\s*([0-9.]+,[0-9]{2})`)

type BoaDica struct{ client *http.Client }

func NewBoaDica(c *http.Client) *BoaDica { return &BoaDica{client: c} }

func (b *BoaDica) Store() domain.Store      { return domain.StoreBoaDica }
func (b *BoaDica) Supports(u *url.URL) bool { return hostMatches(u, "boadica.com.br") }

func (b *BoaDica) Scrape(ctx context.Context, rawURL string) (Scraped, error) {
	doc, _, err := fetchDoc(ctx, b.client, domain.StoreBoaDica, rawURL)
	if err != nil {
		return Scraped{}, err
	}

	model := firstText(doc, ".nome-produto")
	if !validBoaDicaModel(model) {
		model = boaDicaTitle(doc.Find("title").First().Text())
	}
	if !validBoaDicaModel(model) {
		model = modelFromURL(rawURL)
	}
	if model == "" {
		return Scraped{}, domain.NewError(domain.ErrSelectorChanged, domain.StoreBoaDica, rawURL,
			"Nome do produto não encontrado na página", nil)
	}

	rawPrice := firstNonBlank(
		firstAttr(doc, "content", `meta[itemprop="price"]`),
		firstText(doc, `[itemprop="price"]`),
		firstPriceInOwnText(doc),
	)
	if rawPrice == "" {
		return Scraped{}, domain.NewError(domain.ErrPriceNotFound, domain.StoreBoaDica, rawURL,
			"Preço não encontrado na página", nil)
	}

	cents, err := price.Parse(cleanBoaDicaPrice(rawPrice))
	if err != nil {
		return Scraped{}, domain.NewError(domain.ErrPriceNotFound, domain.StoreBoaDica, rawURL,
			"Preço inválido ou não utilizável: "+rawPrice, err)
	}
	return Scraped{Model: model, Price: cents}, nil
}

func validBoaDicaModel(m string) bool {
	return m != "" &&
		!strings.EqualFold(m, "BoaDica") &&
		!strings.Contains(m, "Informações")
}

func boaDicaTitle(title string) string {
	t := strings.TrimSpace(strings.ReplaceAll(title, "BoaDica - ", ""))
	if strings.EqualFold(t, "BoaDica") {
		return ""
	}
	return t
}

func modelFromURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	parts := strings.Split(u.Path, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if strings.TrimSpace(parts[i]) != "" {
			return strings.ToUpper(strings.NewReplacer("-", " ", "_", " ").Replace(parts[i]))
		}
	}
	return ""
}

// Texto bruto do preço pode vir como faixa ("R$ 10,00 a R$ 20,00"): fica só o primeiro valor.
func cleanBoaDicaPrice(raw string) string {
	if m := boaDicaPriceRe.FindStringSubmatch(normalizeSpaces(raw)); m != nil {
		return m[1]
	}
	return raw
}

// Substitui o XPath do Java: primeiro elemento cujo texto próprio contém "R$ 1.234,56".
func firstPriceInOwnText(doc *goquery.Document) string {
	found := ""
	doc.Find("body *").EachWithBreak(func(_ int, s *goquery.Selection) bool {
		switch goquery.NodeName(s) {
		case "script", "style", "noscript":
			return true
		}
		own := s.Contents().FilterFunction(func(_ int, c *goquery.Selection) bool {
			return goquery.NodeName(c) == "#text"
		}).Text()
		if m := boaDicaPriceRe.FindStringSubmatch(normalizeSpaces(own)); m != nil {
			found = m[1]
			return false
		}
		return true
	})
	return found
}
