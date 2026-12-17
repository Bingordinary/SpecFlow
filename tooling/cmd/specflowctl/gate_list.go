package main

import (
	"encoding/csv"
	"fmt"
	"runtime"
	"strings"
)

// A list is one CSV record. Paths are opaque fields, including commas and
// quotes. Shell quoting is a separate step, only for executable commands.
func gateList(values []string) string {
	var b strings.Builder
	w := csv.NewWriter(&b)
	_ = w.Write(values) // strings.Builder never returns a write error
	w.Flush()
	return strings.TrimSuffix(b.String(), "\n")
}

// Display the same fields with spaces between them for a human reader.
func displayGateList(values []string) string {
	fields := make([]string, len(values))
	for i, value := range values {
		fields[i] = value
		if strings.ContainsAny(value, ",\"\r\n") {
			fields[i] = gateList([]string{value})
		}
	}
	return strings.Join(fields, ", ")
}

func parseGateList(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	r := csv.NewReader(strings.NewReader(raw))
	r.TrimLeadingSpace = true
	records, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) != 1 {
		return nil, fmt.Errorf("expected one CSV record")
	}
	for i, field := range records[0] {
		records[0][i] = strings.TrimSpace(field)
		if records[0][i] == "" {
			return nil, fmt.Errorf("empty list entry at position %d", i+1)
		}
	}
	return records[0], nil
}

func gateShellArg(value string) string {
	if value != "" && strings.Trim(value, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_./:@,+%-") == "" {
		return value
	}
	escape := "'\\''"
	if runtime.GOOS == "windows" {
		escape = "''" // PowerShell
	}
	return "'" + strings.ReplaceAll(value, "'", escape) + "'"
}
