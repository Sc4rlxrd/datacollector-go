package scraper

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
)

const (
	userAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0 Safari/537.36"
	maxBody   = 8 << 20
)

func fetchDoc(ctx context.Context, c *http.Client, store domain.Store, rawURL string) (*goquery.Document, *url.URL, error) {
	body, finalURL, err := fetch(ctx, c, store, rawURL)
	if err != nil {
		return nil, nil, err
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(body))
	if err != nil {
		return nil, nil, domain.NewError(domain.ErrUnknown, store, rawURL, "HTML ilegível", err)
	}
	return doc, finalURL, nil
}

// fetch faz o GET e já classifica falhas de rede e status HTTP.
// Não setar Accept-Encoding à mão: o Go só descomprime gzip automaticamente se ele mesmo negociar.
func fetch(ctx context.Context, c *http.Client, store domain.Store, rawURL string) ([]byte, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, nil, domain.NewError(domain.ErrInvalidURL, store, rawURL, "URL inválida", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "pt-BR,pt;q=0.9,en;q=0.5")

	resp, err := c.Do(req)
	if err != nil {
		return nil, nil, classifyTransport(err, store, rawURL)
	}
	defer resp.Body.Close()

	switch sc := resp.StatusCode; {
	case sc == http.StatusNotFound || sc == http.StatusGone:
		return nil, nil, domain.NewError(domain.ErrProductNotFound, store, rawURL, "HTTP "+resp.Status, nil)
	case sc == http.StatusForbidden:
		return nil, nil, domain.NewError(domain.ErrAntiBot, store, rawURL, "HTTP 403: acesso bloqueado", nil)
	case sc == http.StatusTooManyRequests || sc == http.StatusServiceUnavailable:
		return nil, nil, domain.NewError(domain.ErrRateLimited, store, rawURL, "HTTP "+resp.Status, nil)
	case sc >= 400:
		return nil, nil, domain.NewError(domain.ErrUnknown, store, rawURL, "HTTP "+resp.Status, nil)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, nil, classifyTransport(err, store, rawURL)
	}
	if dir := os.Getenv("COLLECTOR_DEBUG_DIR"); dir != "" {
		dumpBody(dir, store, body)
	}
	return body, resp.Request.URL, nil
}

func classifyTransport(err error, store domain.Store, rawURL string) error {
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return domain.NewError(domain.ErrTimeout, store, rawURL, "tempo limite excedido", err)
	}
	if errors.Is(err, context.Canceled) {
		return err // cancelamento pelo usuário, o runner trata
	}
	return domain.NewError(domain.ErrNetwork, store, rawURL, "erro de rede", err)
}

// dumpBody grava o corpo recebido quando COLLECTOR_DEBUG_DIR está definido.
func dumpBody(dir string, store domain.Store, body []byte) {
	_ = os.MkdirAll(dir, 0o755)
	name := fmt.Sprintf("%s-%d.html", strings.ReplaceAll(strings.ToLower(string(store)), " ", "-"), time.Now().UnixNano())
	_ = os.WriteFile(filepath.Join(dir, name), body, 0o644)
}

// Fetcher baixa uma página e devolve o HTML já parseado. Há duas implementações
// HTTP puro (leve) e navegador (pesado, só para lojas que bloqueiam HTTP).
type Fetcher interface {
	Fetch(ctx context.Context, store domain.Store, rawURL string) (*goquery.Document, *url.URL, error)
}

type httpFetcher struct{ client *http.Client }

func NewHTTPFetcher(c *http.Client) Fetcher { return &httpFetcher{client: c} }

func (h *httpFetcher) Fetch(ctx context.Context, store domain.Store, rawURL string) (*goquery.Document, *url.URL, error) {
	return fetchDoc(ctx, h.client, store, rawURL)
}
