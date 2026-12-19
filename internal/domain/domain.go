package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Sc4rlxrd/datacollector-go/internal/price"
)

// Store usa o display name como valor, então o JSON não muda.
type Store string

const (
	StoreAmazon       Store = "Amazon"
	StoreMercadoLivre Store = "Mercado Livre"
	StoreBoaDica      Store = "BoaDica"
	StoreShopee       Store = "Shopee"
	StoreOLX          Store = "OLX"
	StoreKabum        Store = "KaBuM"
	StoreTerabyte     Store = "TerabyteShop"
	StorePichau       Store = "Pichau"
)

type ErrorType string

const (
	ErrNetwork            ErrorType = "NETWORK_ERROR"
	ErrTimeout            ErrorType = "TIMEOUT"
	ErrProductNotFound    ErrorType = "PRODUCT_NOT_FOUND"
	ErrProductUnavailable ErrorType = "PRODUCT_UNAVAILABLE"
	ErrPriceNotFound      ErrorType = "PRICE_NOT_FOUND"
	ErrSelectorChanged    ErrorType = "SELECTOR_CHANGED"
	ErrAntiBot            ErrorType = "ANTI_BOT_BLOCKED"
	ErrRateLimited        ErrorType = "RATE_LIMITED"
	ErrInvalidURL         ErrorType = "INVALID_URL"
	ErrOutOfStock         ErrorType = "OUT_OF_STOCK"
	ErrUnknown            ErrorType = "UNKNOWN"
)

type CollectionError struct {
	Type  ErrorType
	Store Store // vazio quando a loja ainda não foi identificada
	URL   string
	Msg   string
	Err   error
}

func NewError(t ErrorType, s Store, url, msg string, cause error) *CollectionError {
	return &CollectionError{Type: t, Store: s, URL: url, Msg: msg, Err: cause}
}

func (e *CollectionError) StoreName() string {
	if e.Store == "" {
		return "UNKNOWN"
	}
	return string(e.Store)
}

func (e *CollectionError) Error() string {
	return fmt.Sprintf("%s [%s]: %s", e.Type, e.StoreName(), e.Msg)
}

func (e *CollectionError) Unwrap() error { return e.Err }

// TypeOf devolve o tipo classificado ou UNKNOWN.
func TypeOf(err error) ErrorType {
	var ce *CollectionError
	if errors.As(err, &ce) {
		return ce.Type
	}
	return ErrUnknown
}

type Product struct {
	ID             int64
	Store          Store
	Model          string
	Price          price.Cents
	CollectionDate time.Time
	URL            string
}

// MarshalJSON mantém o contrato atual com o dashboard (data como "yyyy-MM-dd HH:mm:ss").
func (p Product) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		ID             int64       `json:"id"`
		Store          Store       `json:"store"`
		Model          string      `json:"model"`
		Price          price.Cents `json:"price"`
		CollectionDate string      `json:"collectionDate"`
		URL            string      `json:"url"`
	}{p.ID, p.Store, p.Model, p.Price, p.CollectionDate.Format("2006-01-02 15:04:05"), p.URL})
}
