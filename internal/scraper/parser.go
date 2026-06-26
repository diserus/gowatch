package scraper

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/diser/gowatch/internal/storage"
)

var metricNameRE = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

func ParseMetrics(r io.Reader, ts time.Time) ([]storage.MetricPoint, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	points := make([]storage.MetricPoint, 0)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}

		point, err := parseMetricLine(line, ts)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNo, err)
		}
		points = append(points, point)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan metrics: %w", err)
	}

	return points, nil
}

func parseMetricLine(line string, ts time.Time) (storage.MetricPoint, error) {
	nameAndLabels, valueText, ok := strings.Cut(line, " ")
	if !ok {
		return storage.MetricPoint{}, fmt.Errorf("missing value")
	}
	valueText = strings.TrimSpace(valueText)
	if strings.Contains(valueText, " ") {
		return storage.MetricPoint{}, fmt.Errorf("unexpected tokens after value")
	}

	name, labels, err := parseNameAndLabels(nameAndLabels)
	if err != nil {
		return storage.MetricPoint{}, err
	}

	value, err := strconv.ParseFloat(valueText, 64)
	if err != nil {
		return storage.MetricPoint{}, fmt.Errorf("parse value: %w", err)
	}

	return storage.MetricPoint{
		Name:      name,
		Labels:    labels,
		Value:     value,
		Timestamp: ts,
	}, nil
}

func parseNameAndLabels(input string) (string, map[string]string, error) {
	if open := strings.IndexByte(input, '{'); open >= 0 {
		if !strings.HasSuffix(input, "}") {
			return "", nil, fmt.Errorf("labels must end with }")
		}
		name := input[:open]
		if err := validateMetricName(name); err != nil {
			return "", nil, err
		}
		labels, err := parseLabels(input[open+1 : len(input)-1])
		if err != nil {
			return "", nil, err
		}
		return name, labels, nil
	}

	if err := validateMetricName(input); err != nil {
		return "", nil, err
	}
	return input, map[string]string{}, nil
}

func validateMetricName(name string) error {
	if !metricNameRE.MatchString(name) {
		return fmt.Errorf("invalid metric name %q", name)
	}
	return nil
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
		if !metricNameRE.MatchString(key) {
			return nil, fmt.Errorf("invalid label name %q", key)
		}

		rest := strings.TrimLeft(input[keyEnd+1:], " \t")
		if !strings.HasPrefix(rest, `"`) {
			return nil, fmt.Errorf("label %q value must be quoted", key)
		}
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
	var b strings.Builder
	escaped := false

	for i := 1; i < len(input); i++ {
		ch := input[i]
		if escaped {
			switch ch {
			case '\\', '"':
				b.WriteByte(ch)
			case 'n':
				b.WriteByte('\n')
			default:
				b.WriteByte(ch)
			}
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == '"' {
			return b.String(), i + 1, nil
		}
		b.WriteByte(ch)
	}

	return "", 0, fmt.Errorf("unterminated quoted value")
}
