package generator

import (
	"fmt"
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

func generateRef(faker *gofakeit.Faker, ref string) (string, error) {
	rs, err := loadRef(ref)
	if err != nil {
		return "", fmt.Errorf("ref %q: %w", ref, err)
	}
	return pickRef(faker, rs), nil
}

func GenerateRow(faker *gofakeit.Faker, columns []schema.Column) (map[string]string, error) {
	row := make(map[string]string)

	for _, col := range columns {
		var value string
		var err error
		if spec, ok := strings.CutPrefix(col.Generator, "calc:"); ok {
			value, err = generateCalc(row, spec)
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

// generateCalc computes one binary arithmetic operation between two numeric
// columns already generated in the same row, e.g. "quantity*price". Operands
// must be plain column names that appear earlier in the column list. It is
// intentionally limited to a single + - * / operation, not an expression language.
func generateCalc(row map[string]string, spec string) (string, error) {
	opIdx := -1
	var op byte
	for i := 0; i < len(spec); i++ {
		c := spec[i]
		if c == '*' || c == '+' || c == '-' || c == '/' {
			opIdx = i
			op = c
			break
		}
	}
	if opIdx <= 0 || opIdx == len(spec)-1 {
		return "", fmt.Errorf("calc: expected <column><op><column> with op in * + - /, got %q", spec)
	}

	leftName := strings.TrimSpace(spec[:opIdx])
	rightName := strings.TrimSpace(spec[opIdx+1:])

	leftVal, ok := row[leftName]
	if !ok {
		return "", fmt.Errorf("calc: column %q not generated yet (it must appear before this column)", leftName)
	}
	rightVal, ok := row[rightName]
	if !ok {
		return "", fmt.Errorf("calc: column %q not generated yet (it must appear before this column)", rightName)
	}

	left, err := strconv.ParseFloat(leftVal, 64)
	if err != nil {
		return "", fmt.Errorf("calc: column %q value %q is not numeric", leftName, leftVal)
	}
	right, err := strconv.ParseFloat(rightVal, 64)
	if err != nil {
		return "", fmt.Errorf("calc: column %q value %q is not numeric", rightName, rightVal)
	}

	var result float64
	switch op {
	case '*':
		result = left * right
	case '+':
		result = left + right
	case '-':
		result = left - right
	case '/':
		if right == 0 {
			return "", fmt.Errorf("calc: division by zero (column %q)", rightName)
		}
		result = left / right
	}

	s := strconv.FormatFloat(result, 'f', 6, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	return s, nil
}
