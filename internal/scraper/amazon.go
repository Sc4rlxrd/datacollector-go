package scraper

import (
	"context"
	"net/http"
	"net/url"

	"github.com/PuerkitoBio/goquery"

	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
	"github.com/Sc4rlxrd/datacollector-go/internal/price"
)

type Amazon struct{ client *http.Client }

func NewAmazon(c *http.Client) *Amazon { return &Amazon{client: c} }

func (a *Amazon) Store() domain.Store { return domain.StoreAmazon }

func (a *Amazon) Supports(u *url.URL) bool {
	return hostMatches(u, "amazon.com.br") || hostMatches(u, "amazon.com")
}

func (a *Amazon) Scrape(ctx context.Context, rawURL string) (Scraped, error) {
	doc, _, err := fetchDoc(ctx, a.client, domain.StoreAmazon, rawURL)
	if err != nil {
		return Scraped{}, err
	}

	model := firstNonBlank(
		firstText(doc, "#productTitle", "h1#title span"),
		firstAttr(doc, "content", `meta[property="og:title"]`),
	)
	if model == "" {
		if isAmazonBlock(doc) {
			return Scraped{}, domain.NewError(domain.ErrAntiBot, domain.StoreAmazon, rawURL,
				"Amazon retornou uma página de verificação (captcha)", nil)
		}
		return Scraped{}, domain.NewError(domain.ErrSelectorChanged, domain.StoreAmazon, rawURL,
			"Nome do produto não encontrado na página", nil)
	}

	rawPrice := firstNonBlank(
		firstAttr(doc, "content", `meta[itemprop="price"]`, `meta[property="product:price:amount"]`),
		firstText(doc,
			"#corePrice_feature_div .a-price .a-offscreen",
			"#corePriceDisplay_desktop_feature_div .a-price .a-offscreen",
			".apexPriceToPay .a-offscreen",
			"#price_inside_buybox",
			"#priceblock_ourprice",
			"#priceblock_dealprice",
		),
	)
	if rawPrice == "" {
		return Scraped{}, domain.NewError(domain.ErrPriceNotFound, domain.StoreAmazon, rawURL,
			"Preço não encontrado na página", nil)
	}

	cents, err := price.Parse(rawPrice)
	if err != nil {
		return Scraped{}, domain.NewError(domain.ErrPriceNotFound, domain.StoreAmazon, rawURL,
			"Preço inválido ou não utilizável: "+rawPrice, err)
	}
	return Scraped{Model: model, Price: cents}, nil
}

// Marcadores baseados no que a página de captcha da Amazon costuma conter;
func isAmazonBlock(doc *goquery.Document) bool {
	if doc.Find(`form[action*="validateCaptcha"]`).Length() > 0 {
		return true
	}
	text := fold(doc.Find("title").First().Text() + " " + doc.Find("body").Text())
	return containsAny(text,
		"robot check",
		"digite os caracteres que voce ve",
		"enter the characters you see below",
		"automated access",
	)
}