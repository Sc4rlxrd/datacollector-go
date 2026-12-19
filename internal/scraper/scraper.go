package scraper

import (
	"context"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
	"github.com/Sc4rlxrd/datacollector-go/internal/price"
)

type Scraped struct {
	Model string
	Price price.Cents
}

type Scraper interface {
	Store() domain.Store
	Supports(u *url.URL) bool
	Scrape(ctx context.Context, rawURL string) (Scraped, error)
}

func hostMatches(u *url.URL, domainName string) bool {
	h := strings.ToLower(u.Hostname())
	return h == domainName || strings.HasSuffix(h, "."+domainName)
}

func firstNonBlank(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func containsAny(s string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}

func normalizeSpaces(s string) string { return strings.Join(strings.Fields(s), " ") }

var foldReplacer = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a",
	"é", "e", "è", "e", "ê", "e", "í", "i", "ì", "i", "î", "i",
	"ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ç", "c",
)

// fold: minúsculas, sem acento, espaços colapsados (equivale ao normalize() do Java).
func fold(s string) string { return normalizeSpaces(foldReplacer.Replace(strings.ToLower(s))) }

func firstText(doc *goquery.Document, selectors ...string) string {
	for _, sel := range selectors {
		out := ""
		doc.Find(sel).EachWithBreak(func(_ int, s *goquery.Selection) bool {
			out = normalizeSpaces(s.Text())
			return out == ""
		})
		if out != "" {
			return out
		}
	}
	return ""
}

func firstAttr(doc *goquery.Document, attr string, selectors ...string) string {
	for _, sel := range selectors {
		out := ""
		doc.Find(sel).EachWithBreak(func(_ int, s *goquery.Selection) bool {
			out = strings.TrimSpace(s.AttrOr(attr, ""))
			return out == ""
		})
		if out != "" {
			return out
		}
	}
	return ""
}
