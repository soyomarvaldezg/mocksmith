package template

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/soyomarvaldezg/mocksmith/internal/render"
	"github.com/soyomarvaldezg/mocksmith/internal/schema"
	"gopkg.in/yaml.v3"
)

type Template struct {
	Name        string     `yaml:"name"`
	Description string     `yaml:"description"`
	Seed        int64      `yaml:"seed"`
	Tables      []TableDef `yaml:"tables"`
}

type TableDef struct {
	Name    string      `yaml:"name"`
	Rows    int         `yaml:"rows"`
	Format  string      `yaml:"format"`
	Columns []ColumnDef `yaml:"columns"`
}

type ColumnDef struct {
	Name       string `yaml:"name"`
	Generator  string `yaml:"generator"`
	Type       string `yaml:"type"`        // optional logical DDL type for schema.sql
	PrimaryKey bool   `yaml:"primary_key"` // include in CREATE TABLE PRIMARY KEY
}

func Load(path string) (*Template, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseData(data)
}

func ParseData(data []byte) (*Template, error) {
	var tmpl Template
	if err := yaml.Unmarshal(data, &tmpl); err != nil {
		return nil, fmt.Errorf("invalid template YAML: %w", err)
	}
	return &tmpl, nil
}

type GenerateOptions struct {
	OutputDir string
	Overrides map[string]int
	DDL       bool              // also emit schema.sql with CREATE TABLE for SQL tables
	Dialect   render.SQLDialect // SQL escaping/DDL dialect; empty behaves as standard
}

func (tmpl *Template) Generate(opts GenerateOptions) error {
	if err := tmpl.checkOverrides(opts.Overrides); err != nil {
		return err
	}

	seed := uint64(tmpl.Seed)
	faker := gofakeit.New(seed)

	// Build schema.sql before any data file is opened so unsupported column
	// types fail without leaving partial output behind.
	if opts.DDL {
		if err := tmpl.writeSchema(opts); err != nil {
			return err
		}
	}

	for _, table := range tmpl.Tables {
		rows := table.Rows
		if n, ok := opts.Overrides[table.Name]; ok {
			rows = n
		}

		cols, err := tmpl.buildColumns(table, opts.OutputDir)
		if err != nil {
			return fmt.Errorf("table %q: %w", table.Name, err)
		}

		ext := formatExt(table.Format)
		filename := table.Name + "." + ext
		if opts.OutputDir != "" {
			filename = filepath.Join(opts.OutputDir, filename)
			if err := os.MkdirAll(opts.OutputDir, 0755); err != nil {
				return fmt.Errorf("table %q: %w", table.Name, err)
			}
		}

		w, closeW, err := openFile(filename)
		if err != nil {
			return fmt.Errorf("table %q: %w", table.Name, err)
		}

		var genErr error
		switch table.Format {
		case "sql":
			genErr = render.SQLWithDialect(faker, w, table.Name, rows, cols, 0, 0, 0, 0, opts.Dialect)
		case "csv":
			genErr = render.CSV(faker, w, rows, cols, 0, 0, 0, 0)
		case "jsonl":
			genErr = render.JSONL(faker, w, rows, cols, 0, 0, 0, 0)
		default:
			closeW()
			return fmt.Errorf("table %q: unsupported format %q", table.Name, table.Format)
		}

		if genErr != nil {
			closeW()
			return fmt.Errorf("table %q: %w", table.Name, genErr)
		}

		if err := closeW(); err != nil {
			return fmt.Errorf("table %q: %w", table.Name, err)
		}

		fmt.Fprintf(os.Stderr, "  ✓ %s (%d rows)\n", filename, rows)
	}

	return nil
}

// buildColumns converts a table definition into schema.Column values. It is the
// single place that resolves ref: paths relative to the output directory and
// copies DDL metadata from YAML, keeping data generation and schema.sql in sync.
func (tmpl *Template) buildColumns(table TableDef, outputDir string) ([]schema.Column, error) {
	args := make([]string, 0, len(table.Columns))
	for _, c := range table.Columns {
		gen := c.Generator
		// Resolve ref: paths relative to the output directory.
		if outputDir != "" && strings.HasPrefix(gen, "ref:") {
			refPath := strings.TrimPrefix(gen, "ref:")
			gen = "ref:" + filepath.Join(outputDir, refPath)
		}
		args = append(args, c.Name+"="+gen)
	}

	cols, err := schema.ParseColumns(args)
	if err != nil {
		return nil, err
	}
	for i := range cols {
		if i < len(table.Columns) {
			cols[i].Type = table.Columns[i].Type
			cols[i].PrimaryKey = table.Columns[i].PrimaryKey
		}
	}
	return cols, nil
}

// writeSchema emits schema.sql containing CREATE TABLE statements for every
// SQL table in template order. CSV/JSONL tables are skipped because they have no
// SQL schema, and SQL data files stay INSERT-only so they can be loaded after
// schema.sql.
func (tmpl *Template) writeSchema(opts GenerateOptions) error {
	var schemaBuf bytes.Buffer
	for _, table := range tmpl.Tables {
		if table.Format != "sql" {
			continue
		}
		cols, err := tmpl.buildColumns(table, opts.OutputDir)
		if err != nil {
			return fmt.Errorf("table %q: %w", table.Name, err)
		}
		if err := render.DDL(&schemaBuf, table.Name, cols, opts.Dialect); err != nil {
			return fmt.Errorf("table %q: %w", table.Name, err)
		}
		schemaBuf.WriteByte('\n') // blank line between CREATE TABLE statements
	}
	if schemaBuf.Len() == 0 {
		return nil
	}

	filename := "schema.sql"
	if opts.OutputDir != "" {
		if err := os.MkdirAll(opts.OutputDir, 0755); err != nil {
			return fmt.Errorf("schema: %w", err)
		}
		filename = filepath.Join(opts.OutputDir, filename)
	}

	w, closeW, err := openFile(filename)
	if err != nil {
		return fmt.Errorf("schema: %w", err)
	}
	if _, err := w.Write(schemaBuf.Bytes()); err != nil {
		closeW()
		return fmt.Errorf("schema: %w", err)
	}
	if err := closeW(); err != nil {
		return fmt.Errorf("schema: %w", err)
	}

	fmt.Fprintf(os.Stderr, "  \u2713 %s\n", filename)
	return nil
}

// checkOverrides rejects --rows entries that name a table the template does
// not define, so a typo fails loudly instead of silently keeping the default
// row count.
func (tmpl *Template) checkOverrides(overrides map[string]int) error {
	if len(overrides) == 0 {
		return nil
	}

	valid := make([]string, 0, len(tmpl.Tables))
	known := make(map[string]struct{}, len(tmpl.Tables))
	for _, table := range tmpl.Tables {
		valid = append(valid, table.Name)
		known[table.Name] = struct{}{}
	}

	unknown := make([]string, 0, len(overrides))
	for name := range overrides {
		if _, ok := known[name]; !ok {
			unknown = append(unknown, strconv.Quote(name))
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	sort.Strings(unknown)

	noun := "table"
	if len(unknown) > 1 {
		noun = "tables"
	}

	return fmt.Errorf("unknown %s %s in --rows (valid tables: %s)",
		noun, strings.Join(unknown, ", "), strings.Join(valid, ", "))
}

func formatExt(format string) string {
	switch format {
	case "sql", "csv", "jsonl":
		return format
	default:
		return "out"
	}
}

func openFile(path string) (io.Writer, func() error, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, nil, err
	}
	return f, f.Close, nil
}

func ParseOverrides(s string) map[string]int {
	if s == "" {
		return nil
	}
	m := make(map[string]int)
	for part := range strings.SplitSeq(s, ",") {
		kv := strings.SplitN(part, ":", 2)
		if len(kv) == 2 {
			if n, err := strconv.Atoi(kv[1]); err == nil {
				m[strings.TrimSpace(kv[0])] = n
			}
		}
	}
	return m
}
