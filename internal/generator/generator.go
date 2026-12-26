package generator

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/soyomarvaldezg/mocksmith/internal/schema"
)

func Generate(faker *gofakeit.Faker, kind string) (string, error) {
	if parts, ok := strings.CutPrefix(kind, "ref:"); ok {
		return generateRef(faker, parts)
	}

	if parts, ok := strings.CutPrefix(kind, "weighted:"); ok {
		return generateWeighted(faker, parts)
	}

	if parts, ok := strings.CutPrefix(kind, "enum:"); ok {
		return generateEnum(faker, parts)
	}

	val, err := faker.Generate("{" + kind + "}")
	if err != nil {
		return "", fmt.Errorf("generator %q: %w", kind, err)
	}
	if strings.HasPrefix(val, "{") && strings.HasSuffix(val, "}") {
		return "", fmt.Errorf("unknown generator: %s", kind)
	}
	return val, nil
}

func generateWeighted(faker *gofakeit.Faker, spec string) (string, error) {
	parts := strings.Split(spec, ",")
	if len(parts) < 2 {
		return "", fmt.Errorf("weighted requires at least 2 items: weighted:value:weight,value:weight")
	}

	type pair struct {
		value  string
		weight int
	}

	items := make([]pair, 0, len(parts))
	total := 0

	for _, part := range parts {
		idx := strings.LastIndex(part, ":")
		if idx == -1 {
			return "", fmt.Errorf("weighted item %q: expected value:weight format", part)
		}
		value := part[:idx]
		weight, err := strconv.Atoi(part[idx+1:])
		if err != nil || weight < 0 {
			return "", fmt.Errorf("weighted item %q: weight must be a non-negative integer", part)
		}
		if weight > 0 {
			items = append(items, pair{value, weight})
			total += weight
		}
	}

	if total == 0 {
		return "", fmt.Errorf("weighted: total weight is 0")
	}

	roll := faker.Float64() * float64(total)
	cumulative := 0
	for _, item := range items {
		cumulative += item.weight
		if float64(cumulative) >= roll {
			return item.value, nil
		}
	}

	return items[len(items)-1].value, nil
}

// generateEnum picks a value from an explicit categorical list. Plain comma
// separated items are chosen uniformly (enum:pending,paid,shipped); if every
// item uses the value:weight form, weights select the value
// (enum:pending:70,paid:30). Values containing a colon followed by an integer
// are therefore treated as weighted items rather than literal enum values.
func generateEnum(faker *gofakeit.Faker, spec string) (string, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return "", fmt.Errorf("enum: expected at least one value")
	}

	parts := strings.Split(spec, ",")
	values := make([]string, len(parts))
	weights := make([]int, len(parts))
	allWeighted := true

	for i, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			return "", fmt.Errorf("enum: empty value in %q", spec)
		}

		value, weight, ok := splitEnumWeight(item)
		if !ok {
			allWeighted = false
			values[i] = item
			continue
		}
		values[i] = value
		weights[i] = weight
	}

	if allWeighted {
		total := 0
		for _, weight := range weights {
			total += weight
		}
		if total == 0 {
			return "", fmt.Errorf("enum: total weight is 0")
		}

		roll := faker.Float64() * float64(total)
		cumulative := 0
		last := values[0]
		for i, weight := range weights {
			if weight == 0 {
				continue
			}
			last = values[i]
			cumulative += weight
			if float64(cumulative) >= roll {
				return values[i], nil
			}
		}
		return last, nil
	}

	return values[faker.IntN(len(values))], nil
}

// splitEnumWeight detects the value:weight form used by weighted enums. The
// weight suffix is parsed from the last colon so values may contain colons.
func splitEnumWeight(item string) (value string, weight int, ok bool) {
	idx := strings.LastIndex(item, ":")
	if idx <= 0 || idx == len(item)-1 {
		return "", 0, false
	}
	weight, err := strconv.Atoi(strings.TrimSpace(item[idx+1:]))
	if err != nil || weight < 0 {
		return "", 0, false
	}
	value = strings.TrimSpace(item[:idx])
	if value == "" {
		return "", 0, false
	}
	return value, weight, true
}

func generateRef(faker *gofakeit.Faker, ref string) (string, error) {
	rs, err := loadRef(ref)
	if err != nil {
		return "", fmt.Errorf("ref %q: %w", ref, err)
	}
	return pickRef(faker, rs), nil
}

// GenerateRow generates one row, resolving derived generators (calc: and copy:)
// against columns generated earlier in the same row so they can reference
// sibling values.
func GenerateRow(faker *gofakeit.Faker, columns []schema.Column) (map[string]string, error) {
	row := make(map[string]string)

	for _, col := range columns {
		var value string
		var err error
		if isDerivedGenerator(col.Generator) {
			value, err = EvaluateDerived(row, col.Generator)
			if err != nil {
				return nil, fmt.Errorf("column %q: %w", col.Name, err)
			}
		} else {
			value, err = Generate(faker, col.Generator)
			if err != nil {
				return nil, err
			}
		}

		row[col.Name] = value
	}

	return row, nil
}

// isDerivedGenerator reports whether gen is evaluated from sibling columns
// rather than by gofakeit's template engine.
func isDerivedGenerator(gen string) bool {
	return strings.HasPrefix(gen, "calc:") || strings.HasPrefix(gen, "copy:")
}

// DerivedDependencies reports whether gen is a row-derived generator (calc:
// or copy:) and returns the names of the earlier columns it reads. RenderRows
// precomputes this once per column list so large runs do not reparse specs on
// every row.
func DerivedDependencies(gen string) (deps []string, derived bool, err error) {
	if spec, ok := strings.CutPrefix(gen, "calc:"); ok {
		expr, err := parseCalc(spec)
		if err != nil {
			return nil, true, err
		}
		if !expr.left.isLiteral {
			deps = append(deps, expr.left.column)
		}
		if !expr.right.isLiteral {
			deps = append(deps, expr.right.column)
		}
		return deps, true, nil
	}

	if spec, ok := strings.CutPrefix(gen, "copy:"); ok {
		name, err := parseCopy(spec)
		if err != nil {
			return nil, true, err
		}
		return []string{name}, true, nil
	}

	return nil, false, nil
}

// EvaluateDerived renders a row-derived generator (calc: or copy:) using the
// values already present in row. RenderRows also calls it to recompute derived
// columns after data-quality degradation changes one of their sources.
func EvaluateDerived(row map[string]string, gen string) (string, error) {
	if spec, ok := strings.CutPrefix(gen, "calc:"); ok {
		return generateCalc(row, spec)
	}

	if spec, ok := strings.CutPrefix(gen, "copy:"); ok {
		name, err := parseCopy(spec)
		if err != nil {
			return "", err
		}
		value, ok := row[name]
		if !ok {
			return "", fmt.Errorf("copy: column %q not generated yet (it must appear before this column)", name)
		}
		return value, nil
	}

	return "", fmt.Errorf("not a derived generator: %s", gen)
}

// parseCopy extracts the source column name from a copy: spec and rejects an
// empty name early so malformed configs fail before any output is written.
func parseCopy(spec string) (string, error) {
	name := strings.TrimSpace(spec)
	if name == "" {
		return "", fmt.Errorf("copy: expected a column name")
	}
	return name, nil
}

// calcOperand is one side of a calc: expression: either a numeric constant
// (optionally written as a percentage) or the name of an earlier column in
// the same row.
type calcOperand struct {
	name      string // source spelling, used in error messages
	column    string // non-empty when the operand references a column
	literal   float64
	isLiteral bool
}

// calcExpr is a parsed calc: spec: a single binary arithmetic operation with
// optional rounding of the result via round(<expression>,<precision>).
type calcExpr struct {
	left    calcOperand
	op      byte
	right   calcOperand
	roundTo int // -1 when no rounding was requested
}

// generateCalc evaluates a calc: expression against the columns already
// generated in row. Operands may be earlier column names or numeric constants
// (e.g. "price*0.15", "price*15%", "round(price*0.15,2)"). It intentionally
// supports one + - * / operation, not a general expression language; the
// column-order requirement keeps dependencies acyclic and streaming-friendly.
func generateCalc(row map[string]string, spec string) (string, error) {
	expr, err := parseCalc(spec)
	if err != nil {
		return "", err
	}

	left, err := expr.left.resolve(row)
	if err != nil {
		return "", err
	}
	right, err := expr.right.resolve(row)
	if err != nil {
		return "", err
	}

	var result float64
	switch expr.op {
	case '*':
		result = left * right
	case '+':
		result = left + right
	case '-':
		result = left - right
	case '/':
		if right == 0 {
			return "", fmt.Errorf("calc: division by zero (operator operand %q)", expr.right.name)
		}
		result = left / right
	}

	if expr.roundTo >= 0 {
		return strconv.FormatFloat(result, 'f', expr.roundTo, 64), nil
	}

	s := strconv.FormatFloat(result, 'f', 6, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "-0" {
		s = "0"
	}
	return s, nil
}

// parseCalc parses an optional round(<expression>,<precision>) wrapper and the
// single binary arithmetic expression inside it. Precision is capped at 6 to
// match the unrounded output precision and avoid noisy money formatting.
func parseCalc(spec string) (calcExpr, error) {
	s := strings.TrimSpace(spec)
	roundTo := -1

	if strings.HasPrefix(s, "round(") {
		if !strings.HasSuffix(s, ")") {
			return calcExpr{}, fmt.Errorf("calc: expected round(<expression>,<precision>), got %q", spec)
		}
		inner := strings.TrimSpace(s[len("round(") : len(s)-1])
		comma := strings.LastIndex(inner, ",")
		if comma == -1 {
			return calcExpr{}, fmt.Errorf("calc: expected round(<expression>,<precision>), got %q", spec)
		}
		precisionText := strings.TrimSpace(inner[comma+1:])
		precision, err := strconv.Atoi(precisionText)
		if err != nil || precision < 0 || precision > 6 {
			return calcExpr{}, fmt.Errorf("calc: round precision must be an integer between 0 and 6, got %q", precisionText)
		}
		roundTo = precision
		s = strings.TrimSpace(inner[:comma])
	}

	leftText, op, rightText, err := splitCalcExpr(s)
	if err != nil {
		return calcExpr{}, err
	}
	left, err := parseCalcOperand(leftText)
	if err != nil {
		return calcExpr{}, err
	}
	right, err := parseCalcOperand(rightText)
	if err != nil {
		return calcExpr{}, err
	}

	return calcExpr{left: left, op: op, right: right, roundTo: roundTo}, nil
}

// splitCalcExpr finds the single binary operator in s. A leading sign is kept
// as part of a numeric literal (e.g. "-1*price") instead of being treated as
// subtraction with an empty left operand.
func splitCalcExpr(s string) (string, byte, string, error) {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '*' && c != '+' && c != '-' && c != '/' {
			continue
		}
		if i == 0 {
			if c == '-' || c == '+' {
				continue
			}
			return "", 0, "", fmt.Errorf("calc: expected <left><op><right> with op in * + - /, got %q", s)
		}
		left := strings.TrimSpace(s[:i])
		right := strings.TrimSpace(s[i+1:])
		if left == "" || right == "" {
			return "", 0, "", fmt.Errorf("calc: expected <left><op><right> with op in * + - /, got %q", s)
		}
		return left, c, right, nil
	}
	return "", 0, "", fmt.Errorf("calc: expected <left><op><right> with op in * + - /, got %q", s)
}

// parseCalcOperand classifies one operand as a numeric constant (including a
// trailing percent literal such as 15%) or a column name. Column names are
// resolved later so callers can report which column is missing or non-numeric.
func parseCalcOperand(s string) (calcOperand, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return calcOperand{}, fmt.Errorf("calc: empty operand")
	}

	isPercent := strings.HasSuffix(s, "%")
	literalText := s
	if isPercent {
		literalText = strings.TrimSpace(strings.TrimSuffix(s, "%"))
		if literalText == "" {
			return calcOperand{}, fmt.Errorf("calc: invalid percentage %q", s)
		}
	}

	value, err := strconv.ParseFloat(literalText, 64)
	if err == nil {
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return calcOperand{}, fmt.Errorf("calc: invalid number %q", s)
		}
		if isPercent {
			value /= 100
		}
		return calcOperand{name: s, literal: value, isLiteral: true}, nil
	}
	if isPercent {
		return calcOperand{}, fmt.Errorf("calc: invalid percentage %q", s)
	}
	return calcOperand{name: s, column: s}, nil
}

// resolve returns the numeric value of the operand, reading a column from row
// when the operand is not a literal.
func (op calcOperand) resolve(row map[string]string) (float64, error) {
	if op.isLiteral {
		return op.literal, nil
	}
	raw, ok := row[op.column]
	if !ok {
		return 0, fmt.Errorf("calc: column %q not generated yet (it must appear before this column)", op.column)
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, fmt.Errorf("calc: column %q value %q is not numeric", op.column, raw)
	}
	return value, nil
}
