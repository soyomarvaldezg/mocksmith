package generator

import (
	"math"
	"slices"
	"strconv"
	"testing"
	"time"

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
		{"decimal constant multiply", "price*0.15", "11.8395", false},
		{"percent literal multiply", "price*15%", "11.8395", false},
		{"decimal constant add", "quantity+2", "10", false},
		{"decimal constant subtract", "price-10.5", "68.43", false},
		{"decimal constant divide", "price/2", "39.465", false},
		{"constant on left", "2*quantity", "16", false},
		{"negative constant", "price--10.5", "89.43", false},
		{"round two decimals", "round(price*0.15,2)", "11.84", false},
		{"round zero decimals", "round(price/quantity,0)", "10", false},
		{"round division", "round(price/quantity,2)", "9.87", false},
		{"missing column", "quantity*nope", "", true},
		{"non-numeric operand", "quantity*label", "", true},
		{"divide by zero", "price/zero", "", true},
		{"divide by literal zero", "price/0", "", true},
		{"invalid percentage", "price*abc%", "", true},
		{"round missing precision", "round(price*0.15)", "", true},
		{"round non-integer precision", "round(price*0.15,two)", "", true},
		{"round precision out of range", "round(price*0.15,7)", "", true},
		{"round missing close paren", "round(price*0.15,2", "", true},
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

func TestGenerateRowCopy(t *testing.T) {
	faker := gofakeit.New(42)

	columns := []schema.Column{
		{Name: "order_id", Generator: "uuid"},
		{Name: "payment_order_id", Generator: "copy:order_id"},
	}

	row, err := GenerateRow(faker, columns)
	if err != nil {
		t.Fatalf("GenerateRow with copy: %v", err)
	}
	if row["payment_order_id"] != row["order_id"] {
		t.Errorf("payment_order_id = %q, want order_id %q", row["payment_order_id"], row["order_id"])
	}
}

func TestGenerateRowCopyRequiresEarlierColumn(t *testing.T) {
	faker := gofakeit.New(42)

	columns := []schema.Column{
		{Name: "payment_order_id", Generator: "copy:order_id"},
		{Name: "order_id", Generator: "uuid"},
	}

	if _, err := GenerateRow(faker, columns); err == nil {
		t.Fatal("expected error when copy references a column generated later")
	}
}

func TestGenerateRowCopyEmptyTarget(t *testing.T) {
	faker := gofakeit.New(42)

	columns := []schema.Column{
		{Name: "payment_order_id", Generator: "copy:"},
	}

	if _, err := GenerateRow(faker, columns); err == nil {
		t.Fatal("expected error when copy has no column name")
	}
}

func TestDerivedDependencies(t *testing.T) {
	tests := []struct {
		name        string
		gen         string
		wantDeps    []string
		wantDerived bool
		wantErr     bool
	}{
		{"raw generator", "uuid", nil, false, false},
		{"calc columns", "calc:quantity*price", []string{"quantity", "price"}, true, false},
		{"calc constant", "calc:price*0.15", []string{"price"}, true, false},
		{"calc round", "calc:round(quantity*price,2)", []string{"quantity", "price"}, true, false},
		{"calc only constants", "calc:2*3", nil, true, false},
		{"copy", "copy:order_id", []string{"order_id"}, true, false},
		{"malformed calc", "calc:quantityprice", nil, true, true},
		{"empty copy", "copy:", nil, true, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			deps, derived, err := DerivedDependencies(tt.gen)
			if (err != nil) != tt.wantErr {
				t.Fatalf("DerivedDependencies(%q) error = %v, wantErr %v", tt.gen, err, tt.wantErr)
			}
			if derived != tt.wantDerived {
				t.Errorf("DerivedDependencies(%q) derived = %v, want %v", tt.gen, derived, tt.wantDerived)
			}
			if !tt.wantErr && !slices.Equal(deps, tt.wantDeps) {
				t.Errorf("DerivedDependencies(%q) deps = %v, want %v", tt.gen, deps, tt.wantDeps)
			}
		})
	}
}

func TestEvaluateDerived(t *testing.T) {
	row := map[string]string{
		"order_id": "abc",
		"quantity": "8",
		"price":    "78.93",
	}

	got, err := EvaluateDerived(row, "calc:round(quantity*price,2)")
	if err != nil {
		t.Fatalf("EvaluateDerived calc: %v", err)
	}
	if got != "631.44" {
		t.Errorf("calc result = %q, want 631.44", got)
	}

	got, err = EvaluateDerived(row, "copy:order_id")
	if err != nil {
		t.Fatalf("EvaluateDerived copy: %v", err)
	}
	if got != "abc" {
		t.Errorf("copy result = %q, want abc", got)
	}

	if _, err := EvaluateDerived(row, "copy:missing"); err == nil {
		t.Error("expected error for missing copy source")
	}
	if _, err := EvaluateDerived(row, "uuid"); err == nil {
		t.Error("expected error for non-derived generator")
	}
}

func TestGenerateDateRange(t *testing.T) {
	faker := gofakeit.New(42)
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC)

	for i := range 100 {
		val, err := Generate(faker, "daterange:2024-01-01,2024-12-31")
		if err != nil {
			t.Fatalf("Generate daterange: %v", err)
		}
		got, err := time.Parse("2006-01-02", val)
		if err != nil {
			t.Fatalf("sample %d: daterange value %q is not YYYY-MM-DD: %v", i, val, err)
		}
		if got.Before(start) || got.After(end) {
			t.Fatalf("sample %d: daterange value %q outside 2024-01-01..2024-12-31", i, val)
		}
	}
}

func TestGenerateEnumUniform(t *testing.T) {
	faker := gofakeit.New(42)
	allowed := map[string]bool{"pending": true, "paid": true, "shipped": true}
	seen := map[string]bool{}

	for range 300 {
		val, err := Generate(faker, "enum:pending,paid,shipped")
		if err != nil {
			t.Fatalf("enum: %v", err)
		}
		if !allowed[val] {
			t.Fatalf("enum returned unexpected value %q", val)
		}
		seen[val] = true
	}

	if len(seen) != len(allowed) {
		t.Errorf("enum saw values %v, want all of %v", seen, allowed)
	}
}

func TestGenerateEnumWeighted(t *testing.T) {
	faker := gofakeit.New(42)

	val, err := Generate(faker, "enum:A:100,B:0")
	if err != nil {
		t.Fatalf("enum weighted: %v", err)
	}
	if val != "A" {
		t.Errorf("enum with 100:0 weights should always pick A, got %q", val)
	}

	counts := map[string]int{"A": 0, "B": 0, "C": 0}
	for range 1000 {
		val, err := Generate(faker, "enum:A:50,B:30,C:20")
		if err != nil {
			t.Fatalf("enum weighted: %v", err)
		}
		counts[val]++
	}
	if counts["A"] == 0 || counts["B"] == 0 || counts["C"] == 0 {
		t.Errorf("all weighted enum values should appear, got %v", counts)
	}
	if counts["A"] <= counts["C"] {
		t.Errorf("A (50%%) should dominate C (20%%), got A=%d C=%d", counts["A"], counts["C"])
	}
}

func TestGenerateEnumSingleValue(t *testing.T) {
	faker := gofakeit.New(42)

	for _, spec := range []string{"enum:only", "enum:only:100"} {
		val, err := Generate(faker, spec)
		if err != nil {
			t.Fatalf("Generate(%q): %v", spec, err)
		}
		if val != "only" {
			t.Errorf("Generate(%q) = %q, want only", spec, val)
		}
	}
}

func TestGenerateEnumReproducible(t *testing.T) {
	f1 := gofakeit.New(42)
	f2 := gofakeit.New(42)

	for range 10 {
		v1, err := Generate(f1, "enum:red:1,green:2,blue:3")
		if err != nil {
			t.Fatalf("enum: %v", err)
		}
		v2, err := Generate(f2, "enum:red:1,green:2,blue:3")
		if err != nil {
			t.Fatalf("enum: %v", err)
		}
		if v1 != v2 {
			t.Fatalf("enum not reproducible: %q vs %q", v1, v2)
		}
	}
}

func TestGenerateEnumErrors(t *testing.T) {
	for _, spec := range []string{"enum:", "enum:a,,b", "enum:A:0,B:0"} {
		if _, err := Generate(gofakeit.New(42), spec); err == nil {
			t.Errorf("Generate(%q) expected error, got nil", spec)
		}
	}
}
