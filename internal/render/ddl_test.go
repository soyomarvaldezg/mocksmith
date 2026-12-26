package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/soyomarvaldezg/mocksmith/internal/schema"
)

// ---- DDL tests ----

func TestDDLStandard(t *testing.T) {
	columns := []schema.Column{
		{Name: "id", Generator: "uuid", Type: "uuid", PrimaryKey: true},
		{Name: "customer_id", Generator: "ref:customers.sql.id", Type: "uuid"},
		{Name: "total", Generator: "calc:quantity*price", Type: "decimal"},
		{Name: "created_at", Generator: "daterange:2024-01-01,2024-12-31", Type: "date"},
	}

	var buf bytes.Buffer
	if err := DDL(&buf, "orders", columns, SQLStandard); err != nil {
		t.Fatalf("DDL: %v", err)
	}
	out := buf.String()

	for _, want := range []string{
		"CREATE TABLE orders (",
		"id TEXT",
		"customer_id TEXT",
		"total NUMERIC(18,2)",
		"created_at DATE",
		"PRIMARY KEY (id)",
		"FOREIGN KEY (customer_id) REFERENCES customers(id)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("DDL output missing %q:\n%s", want, out)
		}
	}
	if !strings.HasSuffix(out, ");\n") {
		t.Errorf("DDL output should end with ); and newline, got %q", out)
	}
}

func TestDDLMysql(t *testing.T) {
	columns := []schema.Column{
		{Name: "id", Generator: "uuid", Type: "uuid", PrimaryKey: true},
		{Name: "quantity", Generator: "number:1,10", Type: "integer"},
		{Name: "price", Generator: "price", Type: "float"},
		{Name: "note", Generator: "sentence:5", Type: "text"},
	}

	var buf bytes.Buffer
	if err := DDL(&buf, "items", columns, SQLMySQL); err != nil {
		t.Fatalf("DDL mysql: %v", err)
	}
	out := buf.String()

	for _, want := range []string{
		"id CHAR(36)",
		"quantity INT",
		"price DOUBLE",
		"note TEXT",
		"PRIMARY KEY (id)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("mysql DDL missing %q:\n%s", want, out)
		}
	}
}

func TestDDLInferTypesAndDefaultPrimaryKey(t *testing.T) {
	columns := []schema.Column{
		{Name: "id", Generator: "uuid"},
		{Name: "copy_id", Generator: "copy:id"},
		{Name: "quantity", Generator: "number:1,10"},
		{Name: "price", Generator: "price"},
		{Name: "total", Generator: "calc:quantity*price"},
		{Name: "status", Generator: "enum:pending:1,paid:1"},
		{Name: "rider_id", Generator: "ref:riders.sql.id"},
		{Name: "signup_date", Generator: "daterange:2024-01-01,2024-12-31"},
		{Name: "requested_at", Generator: "daterange:2024-01-01T00:00:00Z,2024-12-31T23:59:59Z,yyyy-MM-dd'T'HH:mm:ss'Z'"},
		{Name: "is_active", Generator: "bool"},
	}

	var buf bytes.Buffer
	if err := DDL(&buf, "rides", columns, SQLMySQL); err != nil {
		t.Fatalf("DDL inference: %v", err)
	}
	out := buf.String()

	for _, want := range []string{
		"id CHAR(36)",
		"copy_id CHAR(36)",
		"quantity INT",
		"price DOUBLE",
		"total DOUBLE",
		"status TEXT",
		"rider_id TEXT",
		"signup_date DATE",
		"requested_at TIMESTAMP",
		"is_active BOOLEAN",
		"PRIMARY KEY (id)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("inferred DDL missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "FOREIGN KEY (copy_id)") {
		t.Errorf("copy: must not be inferred as a foreign key:\n%s", out)
	}
}

func TestDDLExplicitTypeOverridesInference(t *testing.T) {
	columns := []schema.Column{
		{Name: "identifier", Generator: "uuid", Type: "integer"},
	}

	var buf bytes.Buffer
	if err := DDL(&buf, "t", columns, SQLMySQL); err != nil {
		t.Fatalf("DDL: %v", err)
	}
	if !strings.Contains(buf.String(), "identifier INT") {
		t.Errorf("explicit type should override uuid inference:\n%s", buf.String())
	}
}

func TestDDLUnknownTypeError(t *testing.T) {
	columns := []schema.Column{
		{Name: "location", Generator: "city", Type: "geography"},
	}

	var buf bytes.Buffer
	if err := DDL(&buf, "t", columns, SQLStandard); err == nil {
		t.Fatal("expected error for unsupported explicit type")
	}
	if buf.Len() != 0 {
		t.Errorf("DDL should not write partial output on type error, got %q", buf.String())
	}
}

func TestDDLCompositePrimaryKey(t *testing.T) {
	columns := []schema.Column{
		{Name: "tenant_id", Generator: "uuid", PrimaryKey: true},
		{Name: "item_id", Generator: "uuid", PrimaryKey: true},
	}

	var buf bytes.Buffer
	if err := DDL(&buf, "items", columns, SQLStandard); err != nil {
		t.Fatalf("DDL: %v", err)
	}
	if !strings.Contains(buf.String(), "PRIMARY KEY (tenant_id, item_id)") {
		t.Errorf("composite primary key missing:\n%s", buf.String())
	}
}

func TestDDLRefPathWithDirectories(t *testing.T) {
	columns := []schema.Column{
		{Name: "customer_id", Generator: "ref:/tmp/out/customers.sql.id"},
	}

	var buf bytes.Buffer
	if err := DDL(&buf, "orders", columns, SQLStandard); err != nil {
		t.Fatalf("DDL: %v", err)
	}
	if !strings.Contains(buf.String(), "FOREIGN KEY (customer_id) REFERENCES customers(id)") {
		t.Errorf("ref path should resolve to table customers:\n%s", buf.String())
	}
}
