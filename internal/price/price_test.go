package price

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestParse_Valid(t *testing.T) {
	tests := []struct {
		in   string
		want Cents
	}{
		{"R$ 1.299,90", 129990},
		{"R$ 89,99", 8999},
		{"1999,90", 199990},
		{"1.999,00", 199900},
		{"1,999.90", 199990},
		{"R$ 10", 1000},
		{"R$ 1.299", 129900},
		{"1.999.999", 199999900},
		{"  R$ 49,90  ", 4990},
		{"R$ 0,01", 1},
		{"R$ 1\u00a0299,90", 129990},
		{"19.99", 1999},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := Parse(tt.in)
			if err != nil {
				t.Fatalf("Parse(%q) erro inesperado: %v", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("Parse(%q) = %d, want %d", tt.in, got, tt.want)
			}
		})
	}
}

func TestParse_Errors(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want error
	}{
		{"vazio", []string{"", " ", "   ", "\t", "\n"}, ErrEmpty},
		{"sem número", []string{"abc", "Preço indisponível", "Produto sem estoque", "R$ --", "Não informado"}, ErrNoNumber},
		{"zero", []string{"0", "R$ 0", "0,00", "R$ 0,00", "0.00"}, ErrNotPositive},
		{"negativo", []string{"-10", "-10,00", "R$ -89,90"}, ErrNotPositive},
		{"malformado", []string{"R$ 1,2,3", "1,999,90", "99999999999999999999,00"}, ErrInvalid},
	}
	for _, tt := range tests {
		for _, in := range tt.in {
			t.Run(tt.name+"/"+in, func(t *testing.T) {
				got, err := Parse(in)
				if !errors.Is(err, tt.want) {
					t.Fatalf("Parse(%q) err = %v, want %v", in, err, tt.want)
				}
				if got != 0 {
					t.Errorf("Parse(%q) = %d em caso de erro, want 0", in, got)
				}
			})
		}
	}
}

func TestFromDecimal(t *testing.T) {
	valid := []struct {
		in   string
		want Cents
	}{
		{"1999.9", 199990},
		{"1999", 199900},
		{"10.005", 1001}, // HALF_UP
		{"10.004", 1000},
	}
	for _, tt := range valid {
		got, err := FromDecimal(tt.in)
		if err != nil || got != tt.want {
			t.Errorf("FromDecimal(%q) = %d, %v; want %d", tt.in, got, err, tt.want)
		}
	}

	invalid := []struct {
		in   string
		want error
	}{
		{"", ErrInvalid},
		{"abc", ErrInvalid},
		{"1e3", ErrInvalid},
		{"-5", ErrInvalid},
		{"1999,90", ErrInvalid},
		{"0", ErrNotPositive},
		{"0.00", ErrNotPositive},
	}
	for _, tt := range invalid {
		if _, err := FromDecimal(tt.in); !errors.Is(err, tt.want) {
			t.Errorf("FromDecimal(%q) err = %v, want %v", tt.in, err, tt.want)
		}
	}
}

func TestCents_MarshalJSON(t *testing.T) {
	tests := []struct {
		in   Cents
		want string
	}{
		{199990, "1999.90"},
		{1000, "10.00"},
		{1, "0.01"},
		{5, "0.05"},
	}
	for _, tt := range tests {
		b, err := json.Marshal(tt.in)
		if err != nil || string(b) != tt.want {
			t.Errorf("Marshal(%d) = %s, %v; want %s", tt.in, b, err, tt.want)
		}
	}
}
