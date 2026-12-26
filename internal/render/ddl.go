package render

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/soyomarvaldezg/mocksmith/internal/schema"
)

// DDL writes a CREATE TABLE statement for table. Column types come from the
// explicit schema.Column.Type override when present; otherwise they are
// inferred best-effort from the generator. A column named "id" becomes the
// primary key when no column is explicitly marked PrimaryKey, and ref:
// generators become FOREIGN KEY constraints pointing at the referenced file's
// table name. The statement is built in memory before writing so unsupported
// types fail without emitting partial SQL.
func DDL(w io.Writer, table string, columns []schema.Column, dialect SQLDialect) error {
	lines := make([]string, 0, len(columns)+2)
	priorTypes := make(map[string]string, len(columns))

	for _, col := range columns {
		logical := strings.ToLower(strings.TrimSpace(col.Type))
		if logical == "" {
			logical = inferLogicalType(col.Generator, priorTypes)
		}
		sqlType, err := sqlTypeFor(logical, dialect)
		if err != nil {
			return fmt.Errorf("column %q: %w", col.Name, err)
		}
		lines = append(lines, fmt.Sprintf("  %s %s", col.Name, sqlType))
		priorTypes[col.Name] = logical
	}

	primaryKey := make([]string, 0, len(columns))
	for _, col := range columns {
		if col.PrimaryKey {
			primaryKey = append(primaryKey, col.Name)
		}
	}
	// CLI invocations have no YAML metadata, so an unmarked id column is the
	// conventional primary key. Templates can opt out by marking another column
	// explicitly or use a composite key by marking several.
	if len(primaryKey) == 0 {
		for _, col := range columns {
			if col.Name == "id" {
				primaryKey = append(primaryKey, col.Name)
				break
			}
		}
	}
	if len(primaryKey) > 0 {
		lines = append(lines, fmt.Sprintf("  PRIMARY KEY (%s)", strings.Join(primaryKey, ", ")))
	}

	for _, col := range columns {
		targetTable, targetColumn, ok := refTarget(col.Generator)
		if !ok {
			continue
		}
		lines = append(lines, fmt.Sprintf("  FOREIGN KEY (%s) REFERENCES %s(%s)", col.Name, targetTable, targetColumn))
	}

	_, err := fmt.Fprintf(w, "CREATE TABLE %s (\n%s\n);\n", table, strings.Join(lines, ",\n"))
	return err
}

// inferLogicalType maps a generator spec to the closest portable logical SQL
// type. It is intentionally best-effort: ambiguous values (ref:, weighted
// enums, arbitrary text generators) fall back to text, while templates can
// override any column with an explicit type in YAML. priorTypes lets a copy:
// column inherit the type inferred for the source column before it.
func inferLogicalType(gen string, priorTypes map[string]string) string {
	gen = strings.TrimSpace(gen)

	switch {
	case gen == "uuid":
		return "uuid"
	case strings.HasPrefix(gen, "ref:"):
		return "text"
	case strings.HasPrefix(gen, "copy:"):
		source := strings.TrimSpace(strings.TrimPrefix(gen, "copy:"))
		if logical, ok := priorTypes[source]; ok {
			return logical
		}
		return "text"
	case strings.HasPrefix(gen, "calc:"):
		return "float"
	case strings.HasPrefix(gen, "enum:"), strings.HasPrefix(gen, "weighted:"), strings.HasPrefix(gen, "regex:"):
		return "text"
	case gen == "date", gen == "pastdate", gen == "futuredate":
		return "date"
	case strings.HasPrefix(gen, "daterange:"):
		// daterange defaults to yyyy-MM-dd; a third format argument containing
		// time tokens upgrades the inferred type to timestamp.
		if daterangeFormatHasTime(gen) {
			return "timestamp"
		}
		return "date"
	case gen == "timestamp":
		return "timestamp"
	case gen == "bool", gen == "boolean":
		return "boolean"
	case gen == "price", gen == "latitude", gen == "longitude",
		strings.HasPrefix(gen, "float64"), strings.HasPrefix(gen, "float32"):
		return "float"
	case isIntegerGenerator(gen):
		return "integer"
	default:
		return "text"
	}
}

// isIntegerGenerator reports whether gen emits whole numbers, so DDL can use
// an integer column instead of defaulting everything to text.
func isIntegerGenerator(gen string) bool {
	switch gen {
	case "number", "intrange", "digit", "httpstatuscode", "year", "month", "day", "hour", "minute", "second":
		return true
	}
	for _, prefix := range []string{"number:", "intrange:"} {
		if strings.HasPrefix(gen, prefix) {
			return true
		}
	}
	return false
}

// daterangeFormatHasTime reports whether a daterange spec has an explicit
// format with time tokens (Java-style HH/mm/ss, Go-style 15/04/05, or a colon).
func daterangeFormatHasTime(gen string) bool {
	spec, ok := strings.CutPrefix(gen, "daterange:")
	if !ok {
		return false
	}
	parts := strings.SplitN(spec, ",", 3)
	if len(parts) < 3 {
		return false
	}
	format := parts[2]
	return strings.Contains(format, "HH") ||
		strings.Contains(format, "mm") ||
		strings.Contains(format, "ss") ||
		strings.Contains(format, "15") ||
		strings.Contains(format, "04") ||
		strings.Contains(format, "05") ||
		strings.Contains(format, ":")
}

// sqlTypeFor translates a logical type into dialect-specific SQL DDL syntax.
// MySQL maps UUIDs to CHAR(36) because it has no native UUID type and TEXT
// primary keys cannot be indexed without a prefix length.
func sqlTypeFor(logical string, dialect SQLDialect) (string, error) {
	mysql := dialect == SQLMySQL

	switch strings.ToLower(strings.TrimSpace(logical)) {
	case "uuid":
		if mysql {
			return "CHAR(36)", nil
		}
		return "TEXT", nil
	case "text", "string":
		return "TEXT", nil
	case "integer", "int":
		if mysql {
			return "INT", nil
		}
		return "INTEGER", nil
	case "bigint":
		return "BIGINT", nil
	case "float", "double":
		if mysql {
			return "DOUBLE", nil
		}
		return "DOUBLE PRECISION", nil
	case "decimal", "numeric", "money":
		if mysql {
			return "DECIMAL(18,2)", nil
		}
		return "NUMERIC(18,2)", nil
	case "boolean", "bool":
		return "BOOLEAN", nil
	case "date":
		return "DATE", nil
	case "timestamp", "datetime":
		return "TIMESTAMP", nil
	default:
		return "", fmt.Errorf("unsupported column type %q (use uuid, text, integer, bigint, float, decimal, boolean, date, or timestamp)", logical)
	}
}

// refTarget extracts the referenced table and column from a ref: generator by
// stripping any directory and file extension from the source path, e.g.
// "ref:out/customers.sql.id" -> ("customers", "id"). It returns ok=false for
// malformed refs so callers can skip them rather than crash DDL generation.
func refTarget(gen string) (table, column string, ok bool) {
	spec, ok := strings.CutPrefix(strings.TrimSpace(gen), "ref:")
	if !ok {
		return "", "", false
	}
	lastDot := strings.LastIndex(spec, ".")
	if lastDot == -1 {
		return "", "", false
	}
	file := spec[:lastDot]
	column = strings.TrimSpace(spec[lastDot+1:])
	base := filepath.Base(file)
	table = strings.TrimSuffix(base, filepath.Ext(base))
	if table == "" || column == "" {
		return "", "", false
	}
	return table, column, true
}
