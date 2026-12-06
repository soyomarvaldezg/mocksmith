package generator

import (
	"math"
	"strconv"
	"testing"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/soyomarvaldezg/mocksmith/internal/schema"
)

func TestGenerate(t *testing.T) {
	faker := gofakeit.New(42)

	tests := []struct {
		kind    string
		wantErr bool
	}{
		{"uuid", false},
		{"firstname", false},
		{"lastname", false},
		{"email", false},
		{"date", false},
		{"phone", false},
		{"city", false},
		{"country", false},
		{"ipv4address", false},
		{"price", false},
		{"creditcardnumber", false},
		{"sentence:30", false},
		{"number:1,100", false},
		{"no_existe_esto", true},
	}

	for _, tt := range tests {
		t.Run(tt.kind, func(t *testing.T) {
			val, err := Generate(faker, tt.kind)
			if (err != nil) != tt.wantErr {
				t.Errorf("Generate(%q) error = %v, wantErr %v", tt.kind, err, tt.wantErr)
			}
			if !tt.wantErr && val == "" {
				t.Errorf("Generate(%q) returned empty string", tt.kind)
			}
		})
	}
}

func TestGenerateReproducible(t *testing.T) {
	f1 := gofakeit.New(42)
	f2 := gofakeit.New(42)

	for _, kind := range []string{"uuid", "firstname", "lastname", "email", "phone", "city"} {
		v1, _ := Generate(f1, kind)
		v2, _ := Generate(f2, kind)
		if v1 != v2 {
			t.Errorf("Generate(%q) not reproducible: %q vs %q", kind, v1, v2)
		}
	}
}

func TestGenerateDifferentSeeds(t *testing.T) {
	f1 := gofakeit.New(1)
	f2 := gofakeit.New(9999)

	allSame := true
	for _, kind := range []string{"uuid", "firstname", "lastname"} {
		v1, _ := Generate(f1, kind)
		v2, _ := Generate(f2, kind)
		if v1 == v2 {
			allSame = allSame && true
		} else {
			allSame = false
		}
	}
	if allSame {
		t.Error("different seeds produced identical output for all generators — extremely unlikely")
	}
}

func TestGenerateRow(t *testing.T) {
	faker := gofakeit.New(42)

	columns := []schema.Column{
		{Name: "id", Generator: "uuid"},
		{Name: "first", Generator: "firstname"},
		{Name: "last", Generator: "lastname"},
	}

	row, err := GenerateRow(faker, columns)
	if err != nil {
		t.Fatalf("GenerateRow: %v", err)
	}

	if len(row) != 3 {
		t.Fatalf("expected 3 keys, got %d", len(row))
	}

	for _, col := range columns {
		if v, ok := row[col.Name]; !ok {
			t.Errorf("missing key %q", col.Name)
		} else if v == "" {
			t.Errorf("empty value for %q", col.Name)
		}
	}
}

func TestGenerateRowUnknownGenerator(t *testing.T) {
	faker := gofakeit.New(42)
	columns := []schema.Column{
		{Name: "id", Generator: "uuid"},
		{Name: "bad", Generator: "no_such_generator"},
	}

	_, err := GenerateRow(faker, columns)
	if err == nil {
		t.Error("expected error for unknown generator, got nil")
	}
}

func TestGenerateRowReproducible(t *testing.T) {
	columns := []schema.Column{
		{Name: "id", Generator: "uuid"},
		{Name: "name", Generator: "firstname"},
	}

	f1 := gofakeit.New(42)
	f2 := gofakeit.New(42)

	r1, _ := GenerateRow(f1, columns)
	r2, _ := GenerateRow(f2, columns)

	for k := range r1 {
		if r1[k] != r2[k] {
			t.Errorf("row not reproducible: %q: %q vs %q", k, r1[k], r2[k])
		}
	}
}

func TestGenerateWeighted(t *testing.T) {
	faker := gofakeit.New(42)

	val, err := Generate(faker, "weighted:A:100,B:0")
	if err != nil {
		t.Fatalf("weighted: %v", err)
	}
	if val != "A" {
		t.Errorf("weighted with 100:0 should always pick A, got %q", val)
	}
}

func TestGenerateWeightedDistribution(t *testing.T) {
	faker := gofakeit.New(42)

	counts := map[string]int{"A": 0, "B": 0, "C": 0}
	for range 1000 {
		val, err := Generate(faker, "weighted:A:50,B:30,C:20")
		if err != nil {
			t.Fatalf("weighted: %v", err)
		}
		counts[val]++
	}

	if counts["A"] == 0 || counts["B"] == 0 || counts["C"] == 0 {
		t.Errorf("all values should appear with 1000 rolls, got %v", counts)
	}

	// A (50%) should appear more than C (20%)
	if counts["A"] <= counts["C"] {
		t.Errorf("A (50%%) should dominate C (20%%), got A=%d C=%d", counts["A"], counts["C"])
	}
}

func TestGenerateWeightedReproducible(t *testing.T) {
	f1 := gofakeit.New(42)
	f2 := gofakeit.New(42)

	v1, _ := Generate(f1, "weighted:X:7,Y:3")
	v2, _ := Generate(f2, "weighted:X:7,Y:3")

	if v1 != v2 {
		t.Errorf("weighted not reproducible: %q vs %q", v1, v2)
	}
}

func TestGenerateWeightedZeroTotal(t *testing.T) {
	faker := gofakeit.New(42)

	_, err := Generate(faker, "weighted:A:0,B:0")
	if err == nil {
		t.Error("expected error for zero total weight")
	}
}

func TestGenerateWeightedBadFormat(t *testing.T) {
	faker := gofakeit.New(42)

	_, err := Generate(faker, "weighted:nocolon")
	if err == nil {
		t.Error("expected error for missing colon")
	}

	_, err = Generate(faker, "weighted:A:bad")
	if err == nil {
		t.Error("expected error for non-integer weight")
	}
}

func TestGenerateWeightedWithRow(t *testing.T) {
	faker := gofakeit.New(42)

	columns := []schema.Column{
		{Name: "id", Generator: "uuid"},
		{Name: "status", Generator: "weighted:active:80,inactive:20"},
	}

	row, err := GenerateRow(faker, columns)
	if err != nil {
		t.Fatalf("GenerateRow with weighted: %v", err)
	}

	if row["id"] == "" {
		t.Error("uuid column empty")
	}
	if row["status"] != "active" && row["status"] != "inactive" {
		t.Errorf("unexpected weighted value: %q", row["status"])
	}
}

func TestGenerateCalc(t *testing.T) {
	row := map[string]string{
		"quantity": "8",
		"price":    "78.93",
		"zero":     "0",
		"label":    "abc",
	}

	tests := []struct {
		name    string
		spec    string
		want    string
		wantErr bool
	}{
		{"multiply", "quantity*price", "631.44", false},
		{"add", "quantity+price", "86.93", false},
		{"subtract", "price-quantity", "70.93", false},
		{"divide", "price/quantity", "9.86625", false},
		{"missing column", "quantity*nope", "", true},
		{"non-numeric operand", "quantity*label", "", true},
		{"divide by zero", "price/zero", "", true},
		{"no operator", "quantityprice", "", true},
		{"empty right operand", "quantity*", "", true},
		{"empty left operand", "*price", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := generateCalc(row, tt.spec)
			if (err != nil) != tt.wantErr {
				t.Fatalf("generateCalc(%q) error = %v, wantErr %v", tt.spec, err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Errorf("generateCalc(%q) = %q, want %q", tt.spec, got, tt.want)
			}
		})
	}
}

func TestGenerateRowCalcRelationship(t *testing.T) {
	faker := gofakeit.New(42)

	columns := []schema.Column{
		{Name: "quantity", Generator: "number:1,10"},
		{Name: "price", Generator: "price"},
		{Name: "total", Generator: "calc:quantity*price"},
	}

	row, err := GenerateRow(faker, columns)
	if err != nil {
		t.Fatalf("GenerateRow with calc: %v", err)
	}

	q, err := strconv.ParseFloat(row["quantity"], 64)
	if err != nil {
		t.Fatalf("quantity not numeric: %q", row["quantity"])
	}
	p, err := strconv.ParseFloat(row["price"], 64)
	if err != nil {
		t.Fatalf("price not numeric: %q", row["price"])
	}
	total, err := strconv.ParseFloat(row["total"], 64)
	if err != nil {
		t.Fatalf("total not numeric: %q", row["total"])
	}

	if math.Abs(total-q*p) > 0.01 {
		t.Errorf("total = %v, want quantity*price = %v", total, q*p)
	}
}

func TestGenerateRowCalcRequiresEarlierColumns(t *testing.T) {
	faker := gofakeit.New(42)

	columns := []schema.Column{
		{Name: "total", Generator: "calc:quantity*price"},
		{Name: "quantity", Generator: "number:1,10"},
		{Name: "price", Generator: "price"},
	}

	if _, err := GenerateRow(faker, columns); err == nil {
		t.Fatal("expected error when calc references a column generated later")
	}
}
