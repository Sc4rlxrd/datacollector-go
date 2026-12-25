
package scraper

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
	"github.com/Sc4rlxrd/datacollector-go/internal/price"
)

var (
	olxJSONLDRe = regexp.MustCompile(`(?is)<script\b[^>]*type\s*=\s*["']application/ld\+json["'][^>]*>(.*?)</script\s*>`)

	olxAdViewStateRe = regexp.MustCompile(`(?is)<script\b[^>]*id\s*=\s*["']__ADVIEW_STATE__["'][^>]*>(.*?)</script\s*>`)

	olxDiscountedPriceRe = regexp.MustCompile(`"discountedAdPriceValue"\s*:\s*([0-9]+(?:[.,][0-9]+)?)`)
)

type OLX struct {
	fetcher Fetcher
}

func NewOLX(f Fetcher) *OLX {
	return &OLX{fetcher: f}
}

func (o *OLX) Store() domain.Store {
	return domain.StoreOLX
}

func (o *OLX) Supports(u *url.URL) bool {
	if u == nil {
		return false
	}
	return hostMatches(u, "olx.com.br")
}

func (o *OLX) Scrape(ctx context.Context, rawURL string) (Scraped, error) {
	cleanURL, err := cleanOLXURL(rawURL)
	if err != nil {
		return Scraped{}, domain.NewError(
			domain.ErrInvalidURL, domain.StoreOLX, rawURL,
			"URL inválida para a OLX", err,
		)
	}

	doc, _, err := o.fetcher.Fetch(ctx, domain.StoreOLX, cleanURL)
	if err != nil {
		return Scraped{}, err
	}

	html, err := doc.Html()
	if err != nil {
		return Scraped{}, domain.NewError(
			domain.ErrUnknown, domain.StoreOLX, rawURL,
			"Não foi possível ler o HTML da OLX", err,
		)
	}

	if err := validateOLXContent(html, rawURL); err != nil {
		return Scraped{}, err
	}

	// O ADVIEW é a fonte prioritária para os dados do anúncio.
	adViewModel, adViewPrice := olxAdViewData(html)

	// O JSON-LD permanece como fallback.
	product := olxJSONLDProduct(html)

	model := firstNonBlank(
		adViewModel,
		olxString(product["name"]),
	)

	if model == "" {
		return Scraped{}, domain.NewError(
			domain.ErrSelectorChanged, domain.StoreOLX, rawURL,
			"Nome do produto não encontrado na página da OLX", nil,
		)
	}

	rawPrice := firstNonBlank(
		adViewPrice,
		olxDiscountedPrice(html),
		olxOffersPrice(product["offers"]),
	)

	if rawPrice == "" {
		return Scraped{}, domain.NewError(
			domain.ErrPriceNotFound, domain.StoreOLX, rawURL,
			"Preço não encontrado na página da OLX", nil,
		)
	}

	cents, err := price.Parse(rawPrice)
	if err != nil {
		return Scraped{}, domain.NewError(
			domain.ErrPriceNotFound, domain.StoreOLX, rawURL,
			"Preço inválido na página da OLX: "+rawPrice, err,
		)
	}

	return Scraped{
		Model: model,
		Price: cents,
	}, nil
}

// cleanOLXURL remove query e fragmento, preservando scheme, host e path.
func cleanOLXURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}

	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", fmt.Errorf("protocolo ou domínio inválido")
	}

	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	u.RawFragment = ""

	return u.String(), nil
}

// validateOLXContent reproduz a classificação de bloqueios e anúncios
// indisponíveis feita pelo scraper Java.
func validateOLXContent(html, rawURL string) error {
	normalized := olxNormalize(html)

	switch {
	case strings.Contains(normalized, "attention required"),
		strings.Contains(normalized, "cloudflare ray id"),
		strings.Contains(normalized, "verify you are human"),
		strings.Contains(normalized, "just a moment"):
		return domain.NewError(
			domain.ErrAntiBot, domain.StoreOLX, rawURL,
			"Acesso à OLX bloqueado por proteção anti-bot", nil,
		)

	case containsAny(normalized,
		"este anuncio nao esta mais disponivel",
		"anuncio nao encontrado",
		"pagina nao encontrada",
	):
		return domain.NewError(
			domain.ErrProductNotFound, domain.StoreOLX, rawURL,
			"Anúncio não encontrado ou indisponível na OLX", nil,
		)
	}

	return nil
}

// olxNormalize converte para minúsculas, remove acentos e colapsa espaços.
func olxNormalize(s string) string {
	s = strings.ToLower(s)

	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, normalizeOLXAccents(s))

	return normalizeSpaces(s)
}

// normalizeOLXAccents trata os caracteres acentuados mais comuns em português.
func normalizeOLXAccents(s string) string {
	return strings.NewReplacer(
		"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a",
		"é", "e", "è", "e", "ê", "e", "ë", "e",
		"í", "i", "ì", "i", "î", "i", "ï", "i",
		"ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
		"ú", "u", "ù", "u", "û", "u", "ü", "u",
		"ç", "c",
	).Replace(s)
}

// olxAdViewData extrai nome e preço do estado interno do anúncio da OLX.
// Se o bloco estiver ausente ou inválido, retorna valores vazios.
func olxAdViewData(html string) (string, string) {
	matches := olxAdViewStateRe.FindAllStringSubmatch(html, -1)

	for _, match := range matches {
		if len(match) < 2 {
			continue
		}

		var state struct {
			Queries []struct {
				State struct {
					Data struct {
						Subject    string `json:"subject"`
						PriceValue string `json:"priceValue"`
						Price      string `json:"price"`
					} `json:"data"`
				} `json:"state"`
			} `json:"queries"`
		}

		if err := json.Unmarshal([]byte(match[1]), &state); err != nil {
			continue
		}

		for _, query := range state.Queries {
			data := query.State.Data

			model := strings.TrimSpace(data.Subject)
			rawPrice := firstNonBlank(data.PriceValue, data.Price)

			if model != "" || rawPrice != "" {
				return model, rawPrice
			}
		}
	}

	return "", ""
}

func olxDiscountedPrice(html string) string {
	match := olxDiscountedPriceRe.FindStringSubmatch(html)
	if len(match) < 2 {
		return ""
	}
	return strings.TrimSpace(match[1])
}

// olxJSONLDProduct procura recursivamente um objeto cujo @type seja Product.
// Os blocos JSON-LD inválidos são ignorados.
func olxJSONLDProduct(html string) map[string]any {
	matches := olxJSONLDRe.FindAllStringSubmatch(html, -1)

	for _, match := range matches {
		if len(match) < 2 {
			continue
		}

		var data any
		decoder := json.NewDecoder(strings.NewReader(match[1]))
		decoder.UseNumber()

		if err := decoder.Decode(&data); err != nil {
			continue
		}

		if product := findOLXProduct(data); product != nil {
			return product
		}
	}

	return nil
}

func findOLXProduct(value any) map[string]any {
	switch node := value.(type) {
	case []any:
		for _, item := range node {
			if product := findOLXProduct(item); product != nil {
				return product
			}
		}

	case map[string]any:
		if olxIsProductType(node["@type"]) {
			return node
		}

		for _, item := range node {
			if product := findOLXProduct(item); product != nil {
				return product
			}
		}
	}

	return nil
}

func olxIsProductType(value any) bool {
	switch v := value.(type) {
	case string:
		return strings.EqualFold(v, "Product")

	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok && strings.EqualFold(s, "Product") {
				return true
			}
		}
	}

	return false
}

func olxOffersPrice(value any) string {
	switch offers := value.(type) {
	case map[string]any:
		return olxString(offers["price"])

	case []any:
		if len(offers) == 0 {
			return ""
		}

		if first, ok := offers[0].(map[string]any); ok {
			return olxString(first["price"])
		}
	}

	return ""
}

func olxString(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)

	case json.Number:
		return v.String()

	case float64:
		return fmt.Sprint(v)

	case int:
		return fmt.Sprint(v)

	case int64:
		return fmt.Sprint(v)
	}

	return ""
}
