package storage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
)

func openTemp(t *testing.T) (*SQLite, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dados", "price-monitor.db") // o diretório "dados" não existe ainda
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

func sample() []domain.Product {
	d := time.Date(2026, 12, 20, 19, 43, 45, 0, time.UTC)
	return []domain.Product{
		{Store: domain.StoreKabum, Model: `Notebook 16" WQXGA`, Price: 1092405, CollectionDate: d, URL: "https://www.kabum.com.br/produto/1/x"},
		{Store: domain.StoreAmazon, Model: "Caixa de Som", Price: 140275, CollectionDate: d.Add(3 * time.Hour), URL: "https://www.amazon.com.br/dp/B0"},
	}
}

func TestSQLite_SaveAndFindAll(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	in := sample()
	for _, p := range in {
		if err := s.Save(ctx, p); err != nil {
			t.Fatalf("Save: %v", err)
		}
	}

	got, err := s.FindAll(ctx)
	if err != nil {
		t.Fatalf("FindAll: %v", err)
	}
	if len(got) != len(in) {
		t.Fatalf("len = %d, want %d", len(got), len(in))
	}
	for i := range in {
		if got[i].ID != int64(i+1) {
			t.Errorf("ID[%d] = %d, want %d", i, got[i].ID, i+1)
		}
		if got[i].Store != in[i].Store || got[i].Model != in[i].Model || got[i].Price != in[i].Price || got[i].URL != in[i].URL {
			t.Errorf("registro %d diferente: got %+v, want %+v", i, got[i], in[i])
		}
		if !got[i].CollectionDate.Equal(in[i].CollectionDate) {
			t.Errorf("data %d = %v, want %v", i, got[i].CollectionDate, in[i].CollectionDate)
		}
	}
}

func TestSQLite_ReopenKeepsData(t *testing.T) {
	ctx := context.Background()
	s, path := openTemp(t)
	if err := s.Save(ctx, sample()[0]); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	s2, err := Open(path) // reabrir roda a migração de novo, sem recriar nada
	if err != nil {
		t.Fatalf("Open (2ª vez): %v", err)
	}
	defer s2.Close()

	got, err := s2.FindAll(ctx)
	if err != nil || len(got) != 1 {
		t.Fatalf("FindAll = %d registros, err = %v; want 1", len(got), err)
	}
}

func TestSQLite_RejectsNonPositivePrice(t *testing.T) {
	s, _ := openTemp(t)
	p := sample()[0]
	p.Price = 0
	if err := s.Save(context.Background(), p); err == nil {
		t.Fatal("Save com preço zero deveria falhar")
	}
}

func TestSQLite_JSONContractWithDashboard(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t)
	if err := s.Save(ctx, sample()[0]); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := s.FindAll(ctx)
	if err != nil {
		t.Fatalf("FindAll: %v", err)
	}

	b, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	for _, want := range []string{
		`"id":1`,
		`"store":"KaBuM"`,
		`"price":10924.05`,
		`"collectionDate":"2026-12-20 19:43:45"`,
		`"url":"https://www.kabum.com.br/produto/1/x"`,
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("JSON sem %s: %s", want, b)
		}
	}
}

func TestSQLite_OpenFailsWhenNotWritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignora permissões de arquivo")
	}
	s, path := openTemp(t)
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	dir := filepath.Dir(path)
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	if _, err := Open(path); err == nil {
		t.Fatal("Open deveria falhar com o banco sem permissão de escrita")
	}
}
