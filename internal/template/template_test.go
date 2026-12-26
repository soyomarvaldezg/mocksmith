package template

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/soyomarvaldezg/mocksmith/internal/render"
)

func TestParseData(t *testing.T) {
	yaml := []byte(`
name: test
description: test template
seed: 42
tables:
  - name: users
    rows: 10
    format: sql
    columns:
      - name: id
        generator: uuid
      - name: name
        generator: firstname
`)

	tmpl, err := ParseData(yaml)
	if err != nil {
		t.Fatalf("ParseData: %v", err)
	}
	if tmpl.Name != "test" {
		t.Errorf("name = %q, want test", tmpl.Name)
	}
	if len(tmpl.Tables) != 1 {
		t.Fatalf("expected 1 table, got %d", len(tmpl.Tables))
	}
	if tmpl.Tables[0].Name != "users" {
		t.Errorf("table name = %q, want users", tmpl.Tables[0].Name)
	}
	if len(tmpl.Tables[0].Columns) != 2 {
		t.Errorf("expected 2 columns, got %d", len(tmpl.Tables[0].Columns))
	}
}

func TestParseOverrides(t *testing.T) {
	overrides := ParseOverrides("customers:1000,orders:5000")

	if overrides["customers"] != 1000 {
		t.Errorf("customers = %d, want 1000", overrides["customers"])
	}
	if overrides["orders"] != 5000 {
		t.Errorf("orders = %d, want 5000", overrides["orders"])
	}
}

func TestParseOverridesEmpty(t *testing.T) {
	if ParseOverrides("") != nil {
		t.Error("empty overrides should be nil")
	}
}

func TestParseOverridesInvalid(t *testing.T) {
	overrides := ParseOverrides("bad,also=bad,ok:5")
	if overrides["ok"] != 5 {
		t.Errorf("ok = %d, want 5", overrides["ok"])
	}
	if len(overrides) != 1 {
		t.Errorf("expected 1 valid override, got %d", len(overrides))
	}
}

func TestGenerateCreatesFiles(t *testing.T) {
	dir := t.TempDir()

	yaml := []byte(`
name: testgen
seed: 42
tables:
  - name: items
    rows: 5
    format: csv
    columns:
      - name: id
        generator: uuid
      - name: label
        generator: word
`)

	tmpl, err := ParseData(yaml)
	if err != nil {
		t.Fatalf("ParseData: %v", err)
	}

	err = tmpl.Generate(GenerateOptions{OutputDir: dir})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	path := filepath.Join(dir, "items.csv")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	content := string(data)
	if len(content) == 0 {
		t.Error("generated CSV is empty")
	}
}

func TestGenerateWithOverrides(t *testing.T) {
	dir := t.TempDir()

	yaml := []byte(`
name: test_override
seed: 42
tables:
  - name: data
    rows: 10
    format: jsonl
    columns:
      - name: id
        generator: uuid
`)

	tmpl, _ := ParseData(yaml)
	err := tmpl.Generate(GenerateOptions{
		OutputDir: dir,
		Overrides: map[string]int{"data": 3},
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	data, _ := os.ReadFile(filepath.Join(dir, "data.jsonl"))
	lines := 0
	for _, b := range data {
		if b == '\n' {
			lines++
		}
	}
	if lines != 3 {
		t.Errorf("expected 3 lines (overridden from 10), got %d", lines)
	}
}

func TestGenerateMultipleFormats(t *testing.T) {
	dir := t.TempDir()

	yaml := []byte(`
name: multi
seed: 42
tables:
  - name: t1
    rows: 2
    format: sql
    columns:
      - name: id
        generator: uuid
  - name: t2
    rows: 2
    format: jsonl
    columns:
      - name: id
        generator: uuid
`)

	tmpl, _ := ParseData(yaml)
	err := tmpl.Generate(GenerateOptions{OutputDir: dir})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	for _, f := range []string{"t1.sql", "t2.jsonl"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("missing file: %s", f)
		}
	}
}

func TestGenerateRejectsUnknownOverride(t *testing.T) {
	dir := t.TempDir()

	yaml := []byte(`
name: test_unknown_override
seed: 42
tables:
  - name: users
    rows: 5
    format: csv
    columns:
      - name: id
        generator: uuid
  - name: orders
    rows: 5
    format: csv
    columns:
      - name: id
        generator: uuid
`)

	tmpl, err := ParseData(yaml)
	if err != nil {
		t.Fatalf("ParseData: %v", err)
	}

	err = tmpl.Generate(GenerateOptions{
		OutputDir: dir,
		Overrides: map[string]int{"order": 10},
	})
	if err == nil {
		t.Fatal("expected error for unknown table in overrides")
	}

	want := `unknown table "order" in --rows (valid tables: users, orders)`
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("expected no files written on invalid overrides, got %d", len(entries))
	}
}

func TestGenerateDDL(t *testing.T) {
	dir := t.TempDir()

	yaml := []byte(`
name: testddl
seed: 42
tables:
  - name: parents
    rows: 2
    format: sql
    columns:
      - name: id
        generator: uuid
        type: uuid
        primary_key: true
      - name: label
        generator: word
  - name: children
    rows: 2
    format: sql
    columns:
      - name: id
        generator: uuid
        type: uuid
        primary_key: true
      - name: parent_id
        generator: "ref:parents.sql.id"
        type: uuid
  - name: logs
    rows: 2
    format: csv
    columns:
      - name: id
        generator: uuid
`)

	tmpl, err := ParseData(yaml)
	if err != nil {
		t.Fatalf("ParseData: %v", err)
	}
	if err := tmpl.Generate(GenerateOptions{OutputDir: dir, DDL: true}); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "schema.sql"))
	if err != nil {
		t.Fatalf("ReadFile schema.sql: %v", err)
	}
	schema := string(data)

	for _, want := range []string{
		"CREATE TABLE parents (",
		"CREATE TABLE children (",
		"PRIMARY KEY (id)",
		"FOREIGN KEY (parent_id) REFERENCES parents(id)",
	} {
		if !strings.Contains(schema, want) {
			t.Errorf("schema.sql missing %q:\n%s", want, schema)
		}
	}
	if strings.Contains(schema, "CREATE TABLE logs") {
		t.Errorf("CSV table logs should not be in SQL schema:\n%s", schema)
	}

	parentData, err := os.ReadFile(filepath.Join(dir, "parents.sql"))
	if err != nil {
		t.Fatalf("ReadFile parents.sql: %v", err)
	}
	if strings.Contains(string(parentData), "CREATE TABLE") {
		t.Errorf("data file should stay INSERT-only when schema.sql is emitted")
	}
}

func TestGenerateDDLMySQL(t *testing.T) {
	dir := t.TempDir()

	yaml := []byte(`
name: testddlmysql
seed: 42
tables:
  - name: items
    rows: 2
    format: sql
    columns:
      - name: id
        generator: uuid
        type: uuid
        primary_key: true
      - name: price
        generator: price
        type: decimal
`)

	tmpl, err := ParseData(yaml)
	if err != nil {
		t.Fatalf("ParseData: %v", err)
	}
	if err := tmpl.Generate(GenerateOptions{OutputDir: dir, DDL: true, Dialect: render.SQLMySQL}); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, "schema.sql"))
	if err != nil {
		t.Fatalf("ReadFile schema.sql: %v", err)
	}
	schema := string(data)
	for _, want := range []string{"id CHAR(36)", "price DECIMAL(18,2)"} {
		if !strings.Contains(schema, want) {
			t.Errorf("mysql schema missing %q:\n%s", want, schema)
		}
	}
}

func TestGenerateDDLUnknownTypeError(t *testing.T) {
	dir := t.TempDir()

	yaml := []byte(`
name: testddlbad
seed: 42
tables:
  - name: places
    rows: 2
    format: sql
    columns:
      - name: location
        generator: city
        type: geography
`)

	tmpl, err := ParseData(yaml)
	if err != nil {
		t.Fatalf("ParseData: %v", err)
	}
	if err := tmpl.Generate(GenerateOptions{OutputDir: dir, DDL: true}); err == nil {
		t.Fatal("expected error for unsupported explicit column type")
	}
	if _, err := os.Stat(filepath.Join(dir, "schema.sql")); !os.IsNotExist(err) {
		t.Errorf("schema.sql should not exist after DDL type error, stat err = %v", err)
	}
}
