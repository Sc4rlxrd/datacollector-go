package browser

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"

	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
)

const challengeWait = 8 * time.Second

// Fetcher mantém um único navegador por rodada, iniciado só no primeiro uso,
// e abre uma aba nova por URL. Satisfaz scraper.Fetcher.
type Fetcher struct {
	settle time.Duration // espera após o carregamento, para scripts da página terminarem

	mu            sync.Mutex
	started       bool
	isRemote      bool
	browserCtx    context.Context
	cancelBrowser context.CancelFunc
	cancelAlloc   context.CancelFunc
}

func New() *Fetcher { return &Fetcher{settle: 2 * time.Second} }

func options() []chromedp.ExecAllocatorOption {
	opts := append([]chromedp.ExecAllocatorOption(nil), chromedp.DefaultExecAllocatorOptions[:]...)
	opts = append(opts,
		chromedp.NoSandbox, // paridade com o Java (--no-sandbox); necessário em container como root
		chromedp.Flag("disable-gpu", true),
		chromedp.Flag("mute-audio", true),
		chromedp.Flag("lang", "pt-BR"),
		chromedp.WindowSize(1920, 1080),
	)
	if bin := os.Getenv("CHROME_BIN"); bin != "" {
		opts = append(opts, chromedp.ExecPath(bin))
	}
	return opts
}

// newAllocator conecta a um navegador remoto (CHROME_REMOTE_URL) ou inicia um processo local.
func newAllocator() (context.Context, context.CancelFunc, bool) {
	if addr := os.Getenv("CHROME_REMOTE_URL"); addr != "" {
		ctx, cancel := remote.NewAllocator(context.Background(), wsAddress(addr))
		return ctx, cancel, true
	}
	ctx, cancel := chromedp.NewExecAllocator(context.Background(), options()...)
	return ctx, cancel, false
}

// wsAddress aceita http://host:9222 por conveniência e converte para ws://host:9222/.
func wsAddress(addr string) string {
	u, err := url.Parse(addr)
	if err != nil {
		return addr
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	}
	if u.Path == "" {
		u.Path = "/"
	}
	return u.String()
}

func (f *Fetcher) start(ctx context.Context) (context.Context, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.started {
		return f.browserCtx, nil
	}

	allocCtx, cancelAlloc, isRemote := newAllocator()
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx)
	cleanup := func() { cancelBrowser(); cancelAlloc() }

	// Do sem ações só inicia o navegador (ou conecta, no modo remoto). Roda sem timeout próprio,
	// porque a vida do navegador fica presa ao contexto desta chamada, e respeita o contexto de quem chamou.
	errCh := make(chan error, 1)
	go func() { errCh <- chromedp.Do(browserCtx) }()

	select {
	case err := <-errCh:
		if err != nil {
			cleanup()
			return nil, err
		}
	case <-ctx.Done():
		cleanup()
		return nil, ctx.Err()
	}

	f.started, f.isRemote, f.browserCtx = true, isRemote, browserCtx
	f.cancelBrowser, f.cancelAlloc = cancelBrowser, cancelAlloc
	return browserCtx, nil
}

func (f *Fetcher) Fetch(ctx context.Context, store domain.Store, rawURL string) (*goquery.Document, *url.URL, error) {
	fail := func(err error) (*goquery.Document, *url.URL, error) {
		return nil, nil, classify(ctx, err, store, rawURL, "erro do navegador durante a coleta")
	}

	browserCtx, err := f.start(ctx)
	if err != nil {
		return nil, nil, classify(ctx, err, store, rawURL, "não foi possível iniciar ou conectar ao navegador")
	}

	tabCtx, cancelTab := chromedp.NewContext(browserCtx, chromedp.WithNewBrowserContext()) // sessão isolada por URL
	defer cancelTab()
	stop := context.AfterFunc(ctx, cancelTab) // prazo ou cancelamento de quem chamou fecha a aba
	defer stop()

	resp, err := chromedp.Run(tabCtx, chromedp.NavigateResponse(rawURL))
	if err != nil {
		return fail(err)
	}
	if resp != nil {
		status := int(resp.Status)
		if serr := statusError(status, store, rawURL); serr != nil {
			cleared := false
			if status == 403 || status == 503 {
				started := time.Now()
				// Verificação automática do Cloudflare: vem com 403/503 e se libera sozinha.
				cleared = clearChallenge(ctx, tabCtx, challengeWait)
				slog.Info("verificação automática do site",
					"store", store, "liberada", cleared, "espera", time.Since(started).Round(100*time.Millisecond))
			}
			if !cleared {
				if h, herr := chromedp.Run(tabCtx, chromedp.OuterHTML(chromedp.CSS("html"))); herr == nil {
					dump(store, h) // guarda a página de bloqueio para diagnóstico
				}
				return nil, nil, serr
			}
		}
	}

	if err := chromedp.Do(tabCtx,
		chromedp.WaitReady(chromedp.CSS("body")),
		chromedp.Sleep(f.settle),
	); err != nil {
		return fail(err)
	}

	finalURL, err := chromedp.Run(tabCtx, chromedp.Location())
	if err != nil {
		return fail(err)
	}
	html, err := chromedp.Run(tabCtx, chromedp.OuterHTML(chromedp.CSS("html")))
	if err != nil {
		return fail(err)
	}
	dump(store, html)

	doc, err := goquery.NewDocumentFromReader(strings.NewReader(html))
	if err != nil {
		return nil, nil, domain.NewError(domain.ErrUnknown, store, rawURL, "HTML ilegível", err)
	}
	u, err := url.Parse(finalURL)
	if err != nil {
		u, _ = url.Parse(rawURL)
	}
	return doc, u, nil
}

// Close encerra o navegador local. No modo remoto, só fecha as abas e a conexão:
// o Chrome do container continua de pé.
func (f *Fetcher) Close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.started {
		return
	}
	if !f.isRemote {
		tctx, tcancel := context.WithTimeout(f.browserCtx, 10*time.Second)
		_ = chromedp.Cancel(tctx) // fecha o processo local com calma, com limite de espera
		tcancel()
	}
	f.cancelBrowser()
	f.cancelAlloc()
	f.started = false
}

func statusError(status int, store domain.Store, rawURL string) error {
	msg := fmt.Sprintf("HTTP %d", status)
	switch {
	case status == 404 || status == 410:
		return domain.NewError(domain.ErrProductNotFound, store, rawURL, msg, nil)
	case status == 403:
		return domain.NewError(domain.ErrAntiBot, store, rawURL, msg+": acesso bloqueado", nil)
	case status == 429 || status == 503:
		return domain.NewError(domain.ErrRateLimited, store, rawURL, msg, nil)
	case status >= 400:
		return domain.NewError(domain.ErrUnknown, store, rawURL, msg, nil)
	}
	return nil
}

func classify(ctx context.Context, err error, store domain.Store, rawURL, msg string) error {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return domain.NewError(domain.ErrTimeout, store, rawURL, "tempo limite excedido no navegador", err)
	case ctx.Err() != nil:
		return ctx.Err() // cancelamento real (Ctrl+C), o runner encerra a rodada
	case strings.Contains(strings.ToLower(err.Error()), "net::err_"):
		return domain.NewError(domain.ErrNetwork, store, rawURL, "erro de rede no navegador", err)
	}
	return domain.NewError(domain.ErrUnknown, store, rawURL, msg, err)
}

// dump grava o HTML recebido quando COLLECTOR_DEBUG_DIR está definido (mesma ideia do fetch HTTP).
func dump(store domain.Store, html string) {
	dir := os.Getenv("COLLECTOR_DEBUG_DIR")
	if dir == "" {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	name := fmt.Sprintf("%s-browser-%d.html", strings.ReplaceAll(strings.ToLower(string(store)), " ", "-"), time.Now().UnixNano())
	_ = os.WriteFile(filepath.Join(dir, name), []byte(html), 0o644)
}

func isChallengeTitle(title string) bool {
	t := strings.ToLower(title)
	return strings.Contains(t, "just a moment") || strings.Contains(t, "um momento")
}

// clearChallenge devolve true se a aba estava numa verificação automática ("Just a moment...")
// e ela terminou sozinha dentro do prazo. Se o título não for de verificação, devolve false de imediato.
func clearChallenge(ctx, tab context.Context, maxWait time.Duration) bool {
	deadline := time.Now().Add(maxWait)
	seen := false
	for {
		title, err := chromedp.Run(tab, chromedp.Title())
		if err != nil {
			return false
		}
		if !isChallengeTitle(title) {
			return seen
		}
		seen = true
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-time.After(time.Second):
		case <-ctx.Done():
			return false
		}
	}
}
