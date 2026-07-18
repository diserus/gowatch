package query

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/diser/gowatch/internal/storage"
)

var nameRE = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

type Engine struct {
	store storage.Storage
}

type Expression struct {
	MetricName string
	LabelMatch map[string]string
	Rate       bool
}

func NewEngine(store storage.Storage) *Engine {
	return &Engine{store: store}
}

func ParseExpression(input string) (Expression, error) {
	input = strings.TrimSpace(input)
	rate := false

	if strings.HasPrefix(input, "rate(") {
		if !strings.HasSuffix(input, ")") {
			return Expression{}, fmt.Errorf("rate expression must end with )")
		}
		rate = true
		input = strings.TrimSpace(input[len("rate(") : len(input)-1])
	}

	name, labels, err := parseSelector(input)
	if err != nil {
		return Expression{}, err
	}

	return Expression{MetricName: name, LabelMatch: labels, Rate: rate}, nil
}

func (e *Engine) QueryRange(ctx context.Context, expr Expression, from, to time.Time, step time.Duration) ([]storage.Series, error) {
	series, err := e.store.QueryRange(ctx, storage.RangeQuery{
		MetricName: expr.MetricName,
		LabelMatch: expr.LabelMatch,
		From:       from,
		To:         to,
		Step:       step,
	})
	if err != nil {
		return nil, err
	}
	if !expr.Rate {
		return series, nil
	}
	return rateSeries(series), nil
}

func rateSeries(series []storage.Series) []storage.Series {
	result := make([]storage.Series, 0, len(series))
	for _, item := range series {
		if len(item.Points) < 2 {
			item.Points = []storage.Point{}
			result = append(result, item)
			continue
		}
		ratePoints := make([]storage.Point, 0, len(item.Points)-1)
		for i := 1; i < len(item.Points); i++ {
			prev := item.Points[i-1]
			curr := item.Points[i]
			seconds := curr.Timestamp.Sub(prev.Timestamp).Seconds()
			if seconds <= 0 {
				continue
			}
			delta := curr.Value - prev.Value
			if delta < 0 {
				delta = 0
			}
			ratePoints = append(ratePoints, storage.Point{
				Timestamp: curr.Timestamp,
				Value:     delta / seconds,
			})
		}
		item.Points = ratePoints
		result = append(result, item)
	}
	return result
}

func parseSelector(input string) (string, map[string]string, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", nil, fmt.Errorf("empty selector")
	}

	open := strings.IndexByte(input, '{')
	if open < 0 {
		if !nameRE.MatchString(input) {
			return "", nil, fmt.Errorf("invalid metric name %q", input)
		}
		return input, map[string]string{}, nil
	}

	if !strings.HasSuffix(input, "}") {
		return "", nil, fmt.Errorf("selector labels must end with }")
	}
	name := strings.TrimSpace(input[:open])
	if !nameRE.MatchString(name) {
		return "", nil, fmt.Errorf("invalid metric name %q", name)
	}

	labels, err := parseLabels(input[open+1 : len(input)-1])
	if err != nil {
		return "", nil, err
	}
	return name, labels, nil
}

func parseLabels(input string) (map[string]string, error) {
	labels := map[string]string{}
	if strings.TrimSpace(input) == "" {
		return labels, nil
	}

	for len(input) > 0 {
		input = strings.TrimLeft(input, " \t")
		keyEnd := strings.IndexByte(input, '=')
		if keyEnd <= 0 {
			return nil, fmt.Errorf("invalid label")
		}
		key := strings.TrimSpace(input[:keyEnd])
		if !nameRE.MatchString(key) {
			return nil, fmt.Errorf("invalid label name %q", key)
		}

		rest := strings.TrimLeft(input[keyEnd+1:], " \t")
		value, consumed, err := readQuoted(rest)
		if err != nil {
			return nil, fmt.Errorf("label %q: %w", key, err)
		}
		labels[key] = value

		input = strings.TrimLeft(rest[consumed:], " \t")
		if input == "" {
			break
		}
		if input[0] != ',' {
			return nil, fmt.Errorf("expected comma between labels")
		}
		input = input[1:]
	}

	return labels, nil
}

func readQuoted(input string) (string, int, error) {
	if !strings.HasPrefix(input, `"`) {
		return "", 0, fmt.Errorf("value must be quoted")
	}

	escaped := false
	for i := 1; i < len(input); i++ {
		ch := input[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == '"' {
			value, err := strconv.Unquote(input[:i+1])
			if err != nil {
				return "", 0, err
			}
			return value, i + 1, nil
		}
	}
	return "", 0, fmt.Errorf("unterminated quoted value")
}
