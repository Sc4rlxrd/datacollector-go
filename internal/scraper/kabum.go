package scraper

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
	"github.com/Sc4rlxrd/datacollector-go/internal/price"
)

var (
	kabumPixRe   = regexp.MustCompile(`(?i)R\$\s*([0-9.]+,[0-9]{2})\s*[aà]\s+vista\s+no\s+pix`)
	outOfStockRe = regexp.MustCompile(`(?i)OutOfStock|SoldOut|Discontinued`)
)

type Kabum struct{ client *http.Client }

func NewKabum(c *http.Client) *Kabum { return &Kabum{client: c} }

func (k *Kabum) Store() domain.Store      { return domain.StoreKabum }
func (k *Kabum) Supports(u *url.URL) bool { return hostMatches(u, "kabum.com.br") }

type rawData struct {
	name, price string
	available   *bool
}

type productData struct {
	name     string
	price    price.Cents
	hasPrice bool
	inStock  bool
}

func (k *Kabum) Scrape(ctx context.Context, rawURL string) (Scraped, error) {
	body, finalURL, err := fetch(ctx, k.client, domain.StoreKabum, rawURL)
	if err != nil {
		return Scraped{}, err
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return Scraped{}, domain.NewError(domain.ErrUnknown, domain.StoreKabum, rawURL, "HTML ilegível", err)
	}

	if err := k.validate(doc, finalURL, rawURL, false); err != nil {
		return Scraped{}, err
	}

	data := readStructured(doc)
	if data == nil {
		data = readVisible(doc)
	}
	if data == nil {
		if err := k.validate(doc, finalURL, rawURL, true); err != nil {
			return Scraped{}, err
		}
		return Scraped{}, domain.NewError(domain.ErrPriceNotFound, domain.StoreKabum, rawURL,
			"Nome ou preço do produto não encontrados na página", nil)
	}
	if !data.inStock {
		return Scraped{}, domain.NewError(domain.ErrOutOfStock, domain.StoreKabum, rawURL, "Produto esgotado na KaBuM!", nil)
	}
	return Scraped{Model: data.name, Price: data.price}, nil
}

func readStructured(doc *goquery.Document) *productData {
	for _, source := range []func(*goquery.Document) *rawData{fromJSONLD, fromNextData} {
		raw := source(doc)
		if raw == nil {
			continue
		}
		inStock := raw.available == nil || *raw.available
		cents, err := price.FromDecimal(raw.price)
		hasPrice := err == nil
		if raw.name == "" || (!hasPrice && inStock) {
			continue
		}
		return &productData{name: raw.name, price: cents, hasPrice: hasPrice, inStock: inStock}
	}
	return nil
}

func fromJSONLD(doc *goquery.Document) *rawData {
	var found *rawData
	doc.Find(`script[type="application/ld+json"]`).EachWithBreak(func(_ int, s *goquery.Selection) bool {
		v, ok := decodeJSON(s.Text())
		if !ok {
			return true
		}
		p := asProduct(v)
		if p == nil {
			return true
		}
		offer := firstOffer(p["offers"])
		if offer == nil {
			return true
		}
		rd := &rawData{name: str(p["name"]), price: str(offer["price"])}
		if a := str(offer["availability"]); a != "" {
			in := !outOfStockRe.MatchString(a)
			rd.available = &in
		}
		found = rd
		return false
	})
	return found
}

func fromNextData(doc *goquery.Document) *rawData {
	text := doc.Find("script#__NEXT_DATA__").First().Text()
	if text == "" {
		return nil
	}
	v, ok := decodeJSON(text)
	if !ok {
		return nil
	}
	p, ok := dig(v, "props", "pageProps", "product").(map[string]any)
	if !ok {
		return nil
	}
	rd := &rawData{name: str(p["title"])}
	if s := str(dig(p, "prices", "priceWithDiscount")); s != "" && s != "0" {
		rd.price = s
	} else {
		rd.price = str(p["price"])
	}
	if b, ok := p["available"].(bool); ok {
		rd.available = &b
	}
	return rd
}

func readVisible(doc *goquery.Document) *productData {
	name := ""
	doc.Find("h1").EachWithBreak(func(_ int, s *goquery.Selection) bool {
		name = strings.TrimSpace(s.Text())
		return name == ""
	})
	if name == "" {
		name = strings.TrimSpace(doc.Find(`meta[property="og:title"]`).AttrOr("content", ""))
	}
	if name == "" {
		return nil
	}
	m := kabumPixRe.FindStringSubmatch(normalizeSpaces(doc.Find("body").Text()))
	if m == nil {
		return nil
	}
	cents, err := price.Parse(m[1])
	if err != nil {
		return nil
	}
	return &productData{name: name, price: cents, hasPrice: true, inStock: true}
}

func (k *Kabum) validate(doc *goquery.Document, finalURL *url.URL, rawURL string, includeBody bool) error {
	u := strings.ToLower(finalURL.String())
	title := fold(doc.Find("title").First().Text())
	body := ""
	if includeBody {
		body = fold(doc.Find("body").Text())
	}

	if containsAny(u, "/challenge", "/verify/", "/captcha", "cf_chl") ||
		containsAny(title, "access denied", "verify you are human", "verifique se voce e humano", "just a moment", "attention required") ||
		containsAny(body, "verify you are human", "verifique se voce e humano", "you have been blocked", "seu acesso foi bloqueado", "acesso temporariamente bloqueado") {
		return domain.NewError(domain.ErrAntiBot, domain.StoreKabum, rawURL, "KaBuM! retornou uma página de bloqueio ou verificação", nil)
	}
	if containsAny(title, "produto nao encontrado", "pagina nao encontrada") ||
		containsAny(body, "produto nao encontrado", "produto inexistente") {
		return domain.NewError(domain.ErrProductNotFound, domain.StoreKabum, rawURL, "Produto da KaBuM! não encontrado", nil)
	}
	return nil
}

// --- helpers de JSON genérico ---

func decodeJSON(text string) (any, bool) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber() // preserva "1999.90" sem passar por float64
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, false
	}
	return v, true
}

func str(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case json.Number:
		return t.String()
	}
	return ""
}

func dig(v any, keys ...string) any {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

func asProduct(v any) map[string]any {
	switch t := v.(type) {
	case map[string]any:
		if str(t["@type"]) == "Product" {
			return t
		}
	case []any:
		for _, it := range t {
			if m, ok := it.(map[string]any); ok && str(m["@type"]) == "Product" {
				return m
			}
		}
	}
	return nil
}

func firstOffer(v any) map[string]any {
	if list, ok := v.([]any); ok {
		if len(list) == 0 {
			return nil
		}
		v = list[0]
	}
	m, _ := v.(map[string]any)
	return m
}
