
package scraper

import (
	"context"
	
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
	"github.com/Sc4rlxrd/datacollector-go/internal/price"
)

type MercadoLivre struct {
	fetcher Fetcher
}

func NewMercadoLivre(f Fetcher) *MercadoLivre {
	return &MercadoLivre{fetcher: f}
}

func (m *MercadoLivre) Store() domain.Store {
	return domain.StoreMercadoLivre
}

func (m *MercadoLivre) Supports(u *url.URL) bool {
	if u == nil {
		return false
	}

	return hostMatches(u, "mercadolivre.com.br") ||
		hostMatches(u, "mercadolivre.com")
}

func (m *MercadoLivre) Scrape(ctx context.Context, rawURL string) (Scraped, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") ||
		u.Hostname() == "" || !m.Supports(u) {
		return Scraped{}, domain.NewError(
			domain.ErrInvalidURL,
			domain.StoreMercadoLivre,
			rawURL,
			"URL inválida para o Mercado Livre",
			err,
		)
	}

	// Preserva a query string: ela pode identificar o anúncio específico.
	doc, finalURL, err := m.fetcher.Fetch(ctx, domain.StoreMercadoLivre, strings.TrimSpace(rawURL))
	if err != nil {
		return Scraped{}, err
	}

	if doc == nil {
		return Scraped{}, domain.NewError(
			domain.ErrUnknown,
			domain.StoreMercadoLivre,
			rawURL,
			"Mercado Livre retornou uma página vazia",
			nil,
		)
	}

	html, err := doc.Html()
	if err != nil {
		return Scraped{}, domain.NewError(
			domain.ErrUnknown,
			domain.StoreMercadoLivre,
			rawURL,
			"Não foi possível ler o HTML do Mercado Livre",
			err,
		)
	}

	if err := validateMercadoLivreContent(doc, html, finalURL, rawURL); err != nil {
		return Scraped{}, err
	}

	model := firstNonBlank(
		firstText(
			doc,
			"h1.ui-pdp-title",
			".ui-pdp-header__title-container h1",
			"h1",
		),
		firstAttr(doc, "content", "meta[property='og:title']"),
	)

	if model == "" {
		return Scraped{}, domain.NewError(
			domain.ErrSelectorChanged,
			domain.StoreMercadoLivre,
			rawURL,
			"Nome do produto não encontrado na página do Mercado Livre",
			nil,
		)
	}

	rawPrice := firstNonBlank(
		firstAttr(
			doc,
			"content",
			"meta[itemprop='price']",
			"meta[property='product:price:amount']",
		),
		mercadoLivrePriceParts(doc),
	)

	if rawPrice == "" {
		return Scraped{}, domain.NewError(
			domain.ErrPriceNotFound,
			domain.StoreMercadoLivre,
			rawURL,
			"Preço não encontrado na página do Mercado Livre",
			nil,
		)
	}

	cents, err := price.Parse(rawPrice)
	if err != nil {
		return Scraped{}, domain.NewError(
			domain.ErrPriceNotFound,
			domain.StoreMercadoLivre,
			rawURL,
			"Preço inválido na página do Mercado Livre: "+rawPrice,
			err,
		)
	}

	return Scraped{
		Model: model,
		Price: cents,
	}, nil
}

// mercadoLivrePriceParts reproduz o fallback visual do scraper Java.
func mercadoLivrePriceParts(doc *goquery.Document) string {
	whole := firstText(
		doc,
		".ui-pdp-price__second-line .andes-money-amount__fraction",
		".ui-pdp-price__main-container .andes-money-amount__fraction",
	)

	if whole == "" {
		return ""
	}

	cents := firstText(
		doc,
		".ui-pdp-price__second-line .andes-money-amount__cents",
		".ui-pdp-price__main-container .andes-money-amount__cents",
	)

	if cents == "" {
		return whole
	}

	return whole + "," + cents
}

// validateMercadoLivreContent identifica páginas vazias, páginas de erro
// e verificações de segurança do Mercado Livre.
func validateMercadoLivreContent(
	doc *goquery.Document,
	html string,
	finalURL *url.URL,
	rawURL string,
) error {
	body := normalizeSpaces(doc.Find("body").Text())
	normalizedBody := fold(body)
	normalizedHTML := fold(html)

	if body == "" {
		return domain.NewError(
			domain.ErrUnknown,
			domain.StoreMercadoLivre,
			rawURL,
			"Mercado Livre retornou uma página vazia",
			nil,
		)
	}

	if finalURL != nil &&
		(strings.Contains(fold(finalURL.Path), "/gz/account-verification") ||
			strings.Contains(fold(finalURL.Path), "/security/suspicious_traffic")) {
		return domain.NewError(
			domain.ErrAntiBot,
			domain.StoreMercadoLivre,
			rawURL,
			"Mercado Livre solicitou verificação de segurança",
			nil,
		)
	}

	if containsAny(
		normalizedBody,
		"captcha",
		"verifique que voce e humano",
		"verifique se voce e humano",
		"para continuar, acesse sua conta",
		"acesso restrito para consultas automatizadas",
	) || containsAny(
		normalizedHTML,
		"gz/account-verification",
		"suspicious-traffic-frontend",
		"negative_traffic",
	) {
		return domain.NewError(
			domain.ErrAntiBot,
			domain.StoreMercadoLivre,
			rawURL,
			"Mercado Livre bloqueou o acesso automatizado ou solicitou verificação",
			nil,
		)
	}

	if containsAny(
		normalizedBody,
		"hubo un error accediendo a esta pagina",
		"ir a la pagina principal",
	) {
		return domain.NewError(
			domain.ErrUnknown,
			domain.StoreMercadoLivre,
			rawURL,
			"Mercado Livre retornou uma página de erro em vez da página do produto",
			nil,
		)
	}

	return nil
}

