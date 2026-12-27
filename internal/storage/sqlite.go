package storage

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // driver "sqlite", em Go puro (sem CGO)

	"github.com/Sc4rlxrd/datacollector-go/internal/domain"
	"github.com/Sc4rlxrd/datacollector-go/internal/price"
)

// A data fica como relógio de parede (America/Sao_Paulo, sem fuso), igual ao LocalDateTime do Java.
const dateLayout = "2006-01-02 15:04:05"

var schemaV1 = []string{
	`CREATE TABLE IF NOT EXISTS product (
		id              INTEGER PRIMARY KEY AUTOINCREMENT,
		store           TEXT    NOT NULL,
		model           TEXT    NOT NULL,
		price_cents     INTEGER NOT NULL CHECK (price_cents > 0),
		collection_date TEXT    NOT NULL,
		url             TEXT    NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS idx_product_url_date ON product (url, collection_date)`,
	`PRAGMA user_version = 1`,
}

// SQLite guarda o histórico de coletas em um único arquivo.
type SQLite struct{ db *sql.DB }

func Open(path string) (*SQLite, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("criando diretório do banco: %w", err)
	}
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("abrindo banco: %w", err)
	}
	db.SetMaxOpenConns(1) // um único escritor: evita "database is locked"

	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := checkWritable(db, path); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &SQLite{db: db}, nil
}

func migrate(db *sql.DB) error {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("lendo versão do schema: %w", err)
	}
	if version >= 1 {
		return nil
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range schemaV1 {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("migrando para o schema v1: %w", err)
		}
	}
	return tx.Commit()
}

func (s *SQLite) Save(ctx context.Context, p domain.Product) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO product (store, model, price_cents, collection_date, url) VALUES (?, ?, ?, ?, ?)`,
		string(p.Store), p.Model, int64(p.Price), p.CollectionDate.Format(dateLayout), p.URL)
	return err
}

// FindAll devolve todo o histórico em ordem de inserção.
func (s *SQLite) FindAll(ctx context.Context) ([]domain.Product, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, store, model, price_cents, collection_date, url FROM product ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.Product
	for rows.Next() {
		var p domain.Product
		var store, date string
		var cents int64
		if err := rows.Scan(&p.ID, &store, &p.Model, &cents, &date, &p.URL); err != nil {
			return nil, err
		}
		t, err := time.Parse(dateLayout, date)
		if err != nil {
			return nil, fmt.Errorf("data inválida na linha %d: %w", p.ID, err)
		}
		p.Store, p.Price, p.CollectionDate = domain.Store(store), price.Cents(cents), t
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *SQLite) Close() error { return s.db.Close() }

// checkWritable regrava a versão atual do schema: falha cedo se o arquivo ou a pasta não aceitarem escrita
// (por exemplo, banco criado por root e coletor rodando como usuário comum).
func checkWritable(db *sql.DB, path string) error {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("lendo versão do schema: %w", err)
	}
	if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, version)); err != nil {
		return fmt.Errorf("o banco não aceita escrita (confira o dono e as permissões de %s): %w", path, err)
	}
	return nil
}
