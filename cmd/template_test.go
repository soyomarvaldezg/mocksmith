package cmd

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/soyomarvaldezg/mocksmith/internal/template"
)

func TestBuiltinTemplatesAvoidConstantListGenerator(t *testing.T) {
	builtins := map[string][]byte{
		"ecommerce":   ecommerceTemplate,
		"weblogs":     weblogsTemplate,
		"iot":         iotTemplate,
		"ridehailing": ridehailingTemplate,
	}

	for name, data := range builtins {
		tmpl, err := template.ParseData(data)
		if err != nil {
			t.Fatalf("%s: ParseData: %v", name, err)
		}
		for _, table := range tmpl.Tables {
			for _, col := range table.Columns {
				if strings.HasPrefix(col.Generator, "randomstring:") {
					t.Errorf("%s.%s.%s uses randomstring:, which returns a constant through the template engine; use weighted:",
						name, table.Name, col.Name)
				}
			}
		}
	}
}

// TestBuiltinTemplatesBoundDates keeps built-in templates from falling back to
// gofakeit's unbounded date generator, which scatters values across centuries
// instead of a realistic, visible window.
func TestBuiltinTemplatesBoundDates(t *testing.T) {
	builtins := map[string][]byte{
		"ecommerce":   ecommerceTemplate,
		"weblogs":     weblogsTemplate,
		"iot":         iotTemplate,
		"ridehailing": ridehailingTemplate,
	}

	for name, data := range builtins {
		tmpl, err := template.ParseData(data)
		if err != nil {
			t.Fatalf("%s: ParseData: %v", name, err)
		}
		for _, table := range tmpl.Tables {
			for _, col := range table.Columns {
				gen := col.Generator
				if gen == "date" || strings.HasPrefix(gen, "date:") {
					t.Errorf("%s.%s.%s uses unbounded %q; use daterange:<start>,<end>",
						name, table.Name, col.Name, gen)
					continue
				}
				if spec, ok := strings.CutPrefix(gen, "daterange:"); ok {
					parts := strings.SplitN(spec, ",", 3)
					if len(parts) < 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
						t.Errorf("%s.%s.%s daterange %q must include explicit start and end dates",
							name, table.Name, col.Name, gen)
					}
				}
			}
		}
	}
}

func TestEcommerceTemplateTables(t *testing.T) {
	tmpl, err := template.ParseData(ecommerceTemplate)
	if err != nil {
		t.Fatalf("ParseData: %v", err)
	}

	names := make([]string, 0, len(tmpl.Tables))
	for _, table := range tmpl.Tables {
		names = append(names, table.Name)
	}

	got := strings.Join(names, ",")
	want := "customers,products,orders"
	if got != want {
		t.Errorf("tables = %q, want %q", got, want)
	}
}

func TestEcommerceOrdersStatusVaries(t *testing.T) {
	dir := t.TempDir()

	tmpl, err := template.ParseData(ecommerceTemplate)
	if err != nil {
		t.Fatalf("ParseData: %v", err)
	}
	if err := tmpl.Generate(template.GenerateOptions{OutputDir: dir}); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "orders.sql"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	lines := strings.Split(string(data), "\n")
	header := lines[0]
	openIdx := strings.Index(header, "(")
	closeIdx := strings.Index(header, ")")
	if openIdx == -1 || closeIdx == -1 {
		t.Fatalf("unexpected header: %s", header)
	}
	colNames := strings.Split(header[openIdx+1:closeIdx], ",")
	statusIdx := -1
	for i, n := range colNames {
		if n == "status" {
			statusIdx = i
		}
	}
	if statusIdx == -1 {
		t.Fatalf("no status column in header: %s", header)
	}

	distinct := make(map[string]bool)
	for _, line := range lines[1:] {
		if !strings.HasPrefix(line, "('") {
			continue
		}
		fields := strings.Split(line, ",")
		if len(fields) <= statusIdx {
			t.Fatalf("unexpected row: %s", line)
		}
		distinct[strings.Trim(fields[statusIdx], "'")] = true
	}

	if len(distinct) < 2 {
		t.Errorf("orders.status has %d distinct values (%v), want more than one", len(distinct), distinct)
	}
}

func TestEcommerceOrdersTotalReconcilable(t *testing.T) {
	dir := t.TempDir()

	tmpl, err := template.ParseData(ecommerceTemplate)
	if err != nil {
		t.Fatalf("ParseData: %v", err)
	}
	if err := tmpl.Generate(template.GenerateOptions{OutputDir: dir}); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "orders.sql"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	lines := strings.Split(string(data), "\n")
	header := lines[0]
	openIdx := strings.Index(header, "(")
	closeIdx := strings.Index(header, ")")
	if openIdx == -1 || closeIdx == -1 {
		t.Fatalf("unexpected header: %s", header)
	}
	colNames := strings.Split(header[openIdx+1:closeIdx], ",")
	idx := make(map[string]int, len(colNames))
	for i, n := range colNames {
		idx[n] = i
	}
	for _, name := range []string{"quantity", "price", "total"} {
		if _, ok := idx[name]; !ok {
			t.Fatalf("orders is missing column %q", name)
		}
	}

	checked := 0
	for _, line := range lines[1:] {
		if !strings.HasPrefix(line, "('") {
			continue
		}
		fields := strings.Split(line, ",")
		q, err := strconv.ParseFloat(fields[idx["quantity"]], 64)
		if err != nil {
			t.Fatalf("quantity not numeric: %q", fields[idx["quantity"]])
		}
		p, err := strconv.ParseFloat(fields[idx["price"]], 64)
		if err != nil {
			t.Fatalf("price not numeric: %q", fields[idx["price"]])
		}
		total, err := strconv.ParseFloat(fields[idx["total"]], 64)
		if err != nil {
			t.Fatalf("total not numeric: %q", fields[idx["total"]])
		}
		if math.Abs(total-q*p) > 0.01 {
			t.Errorf("total = %v, want quantity*price = %v", total, q*p)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no order rows checked")
	}
}

func TestRidehailingTemplateCoherent(t *testing.T) {
	dir := t.TempDir()

	tmpl, err := template.ParseData(ridehailingTemplate)
	if err != nil {
		t.Fatalf("ParseData: %v", err)
	}
	if err := tmpl.Generate(template.GenerateOptions{OutputDir: dir, DDL: true}); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	for _, name := range []string{"riders.sql", "drivers.sql", "rides.sql", "payments.sql", "ratings.sql", "schema.sql"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("missing generated file %s: %v", name, err)
		}
	}

	schemaBytes, err := os.ReadFile(filepath.Join(dir, "schema.sql"))
	if err != nil {
		t.Fatalf("ReadFile schema.sql: %v", err)
	}
	schema := string(schemaBytes)
	for _, want := range []string{
		"FOREIGN KEY (rider_id) REFERENCES riders(id)",
		"FOREIGN KEY (driver_id) REFERENCES drivers(id)",
		"FOREIGN KEY (ride_id) REFERENCES rides(id)",
		"amount NUMERIC(18,2)",
		"commission NUMERIC(18,2)",
	} {
		if !strings.Contains(schema, want) {
			t.Errorf("schema.sql missing %q:\n%s", want, schema)
		}
	}

	data, err := os.ReadFile(filepath.Join(dir, "rides.sql"))
	if err != nil {
		t.Fatalf("ReadFile rides.sql: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	header := lines[0]
	openIdx := strings.Index(header, "(")
	closeIdx := strings.Index(header, ")")
	if openIdx == -1 || closeIdx == -1 {
		t.Fatalf("unexpected rides header: %s", header)
	}
	colNames := strings.Split(header[openIdx+1:closeIdx], ",")
	idx := make(map[string]int, len(colNames))
	for i, n := range colNames {
		idx[n] = i
	}
	for _, name := range []string{"base_fare", "surge_multiplier", "distance_km", "amount", "commission", "status", "requested_at"} {
		if _, ok := idx[name]; !ok {
			t.Fatalf("rides is missing column %q", name)
		}
	}

	allowedStatus := map[string]bool{
		"requested": true, "accepted": true, "in_progress": true, "completed": true, "cancelled": true,
	}
	statuses := make(map[string]bool)
	checked := 0
	for _, line := range lines[1:] {
		if !strings.HasPrefix(line, "(") {
			continue
		}
		line = strings.TrimSpace(line)
		line = strings.TrimPrefix(line, "(")
		line = strings.TrimSuffix(line, "),")
		line = strings.TrimSuffix(line, ");")
		fields := strings.Split(line, ",")
		if len(fields) != len(colNames) {
			t.Fatalf("rides row has %d fields, want %d: %s", len(fields), len(colNames), line)
		}

		distance, err := strconv.ParseFloat(fields[idx["distance_km"]], 64)
		if err != nil {
			t.Fatalf("distance_km not numeric: %q", fields[idx["distance_km"]])
		}
		if distance < 1 || distance > 30 {
			t.Errorf("distance_km = %v, want within [1,30]", distance)
		}

		base, err := strconv.ParseFloat(fields[idx["base_fare"]], 64)
		if err != nil {
			t.Fatalf("base_fare not numeric: %q", fields[idx["base_fare"]])
		}
		surge, err := strconv.ParseFloat(fields[idx["surge_multiplier"]], 64)
		if err != nil {
			t.Fatalf("surge_multiplier not numeric: %q", fields[idx["surge_multiplier"]])
		}
		amount, err := strconv.ParseFloat(fields[idx["amount"]], 64)
		if err != nil {
			t.Fatalf("amount not numeric: %q", fields[idx["amount"]])
		}
		commission, err := strconv.ParseFloat(fields[idx["commission"]], 64)
		if err != nil {
			t.Fatalf("commission not numeric: %q", fields[idx["commission"]])
		}

		wantAmount := math.Round(base*surge*100) / 100
		if math.Abs(amount-wantAmount) > 0.011 {
			t.Errorf("amount = %v, want round(base_fare*surge,2) = %v", amount, wantAmount)
		}
		wantCommission := math.Round(amount*0.15*100) / 100
		if math.Abs(commission-wantCommission) > 0.011 {
			t.Errorf("commission = %v, want round(amount*15%%,2) = %v", commission, wantCommission)
		}

		status := strings.Trim(fields[idx["status"]], "'")
		if !allowedStatus[status] {
			t.Errorf("unexpected ride status %q", status)
		}
		statuses[status] = true

		requestedAt := strings.Trim(fields[idx["requested_at"]], "'")
		parsed, err := time.Parse(time.RFC3339, requestedAt)
		if err != nil {
			t.Errorf("requested_at %q is not RFC3339: %v", requestedAt, err)
		} else if parsed.Year() != 2024 {
			t.Errorf("requested_at %q outside 2024 window", requestedAt)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("no ride rows checked")
	}
	if len(statuses) < 2 {
		t.Errorf("rides.status has %d distinct values (%v), want more than one", len(statuses), statuses)
	}
}

// TestBuiltinTemplatesAvoidUnboundedFloat64 catches `float64:min,max`, which
// gofakeit ignores (float64 is an unbounded random float). The bounded form is
// `float64range:min,max`.
func TestBuiltinTemplatesAvoidUnboundedFloat64(t *testing.T) {
	builtins := map[string][]byte{
		"ecommerce":   ecommerceTemplate,
		"weblogs":     weblogsTemplate,
		"iot":         iotTemplate,
		"ridehailing": ridehailingTemplate,
	}

	for name, data := range builtins {
		tmpl, err := template.ParseData(data)
		if err != nil {
			t.Fatalf("%s: ParseData: %v", name, err)
		}
		for _, table := range tmpl.Tables {
			for _, col := range table.Columns {
				gen := col.Generator
				if strings.HasPrefix(gen, "float64:") || strings.HasPrefix(gen, "float32:") {
					t.Errorf("%s.%s.%s uses unbounded %q; use float64range:<min>,<max>",
						name, table.Name, col.Name, gen)
				}
			}
		}
	}
}
