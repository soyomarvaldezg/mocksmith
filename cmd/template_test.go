package cmd

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/soyomarvaldezg/mocksmith/internal/template"
)

func TestBuiltinTemplatesAvoidConstantListGenerator(t *testing.T) {
	builtins := map[string][]byte{
		"ecommerce": ecommerceTemplate,
		"weblogs":   weblogsTemplate,
		"iot":       iotTemplate,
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
