package price

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

var (
	ErrEmpty       = errors.New("preço vazio")
	ErrNoNumber    = errors.New("nenhum número encontrado no preço")
	ErrNotPositive = errors.New("o preço precisa ser maior que zero")
	ErrInvalid     = errors.New("preço inválido")

	negativeRe = regexp.MustCompile(`-\s*[0-9]`)
	nonNumRe   = regexp.MustCompile(`[^0-9,.]`)
	decimalRe  = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
)

// Cents guarda o valor em centavos para evitar ponto flutuante.
type Cents int64

func (c Cents) String() string { return fmt.Sprintf("%d,%02d", c/100, c%100) }

// MarshalJSON emite um número JSON com duas casas (1999.90), como o Jackson fazia.
func (c Cents) MarshalJSON() ([]byte, error) {
	return []byte(fmt.Sprintf("%d.%02d", c/100, c%100)), nil
}

// Parse porta o PriceParser.java: aceita 1.999,90 / 1,999.90 / 1999,90 / 1.999.
func Parse(text string) (Cents, error) {
	if strings.TrimSpace(text) == "" {
		return 0, ErrEmpty
	}
	if negativeRe.MatchString(text) {
		return 0, fmt.Errorf("%w: %q", ErrNotPositive, text)
	}

	n := nonNumRe.ReplaceAllString(text, "")
	if n == "" {
		return 0, fmt.Errorf("%w: %q", ErrNoNumber, text)
	}

	lastComma := strings.LastIndex(n, ",")
	lastDot := strings.LastIndex(n, ".")

	switch {
	case lastComma >= 0 && lastDot >= 0:
		if lastComma > lastDot { // 1.999,90
			n = strings.ReplaceAll(n, ".", "")
			n = strings.ReplaceAll(n, ",", ".")
		} else { // 1,999.90
			n = strings.ReplaceAll(n, ",", "")
		}
	case lastComma >= 0: // 1999,90
		n = strings.ReplaceAll(n, ",", ".")
	case lastDot >= 0:
		decimals := len(n) - lastDot - 1
		if strings.Count(n, ".") > 1 || decimals == 3 { // 1.999 ou 1.999.999
			n = strings.ReplaceAll(n, ".", "")
		}
	}

	c, err := toCents(n)
	if err != nil {
		return 0, fmt.Errorf("%w: %q", err, text)
	}
	return c, nil
}

// FromDecimal converte um decimal já estruturado ("1999.9") vindo de JSON-LD/NEXT_DATA.
func FromDecimal(s string) (Cents, error) {
	s = strings.TrimSpace(s)
	if !decimalRe.MatchString(s) {
		return 0, fmt.Errorf("%w: %q", ErrInvalid, s)
	}
	return toCents(s)
}

func toCents(n string) (Cents, error) {
	r, ok := new(big.Rat).SetString(n)
	if !ok {
		return 0, ErrInvalid
	}
	if r.Sign() <= 0 {
		return 0, ErrNotPositive
	}
	r.Mul(r, big.NewRat(100, 1))
	q, m := new(big.Int).DivMod(r.Num(), r.Denom(), new(big.Int))
	if m.Lsh(m, 1).Cmp(r.Denom()) >= 0 { // HALF_UP
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() {
		return 0, ErrInvalid
	}
	return Cents(q.Int64()), nil
}
