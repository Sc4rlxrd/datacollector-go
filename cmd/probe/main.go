package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Sc4rlxrd/datacollector-go/internal/browser"
	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
)

func main() { os.Exit(run()) }

func run() int {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "uso: probe <url>")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	chrome := browser.New()
	defer chrome.Close()

	doc, finalURL, err := chrome.Fetch(ctx, domain.Store("probe"), os.Args[1])
	if err != nil {
		fmt.Println("erro:", err)
		return 1
	}

	html, _ := doc.Html()
	fmt.Println("url final:     ", finalURL)
	fmt.Println("título:        ", strings.TrimSpace(doc.Find("title").First().Text()))
	fmt.Println("bytes:         ", len(html))
	fmt.Println("ocorrências R$:", strings.Count(html, "R$"))
	fmt.Println("json-ld:       ", doc.Find(`script[type="application/ld+json"]`).Length())
	fmt.Println("__NEXT_DATA__: ", doc.Find("script#__NEXT_DATA__").Length())
	return 0
}
