// Package cmdutil holds what waas's commands share: reading the settings,
// and printing results.
package cmdutil

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/intentd/waas/internal/ci"
	"github.com/intentd/waas/internal/services"
)

// Fill sets what r leaves unset from c: its repository.
func Fill(r *services.Request, c ci.Context) {
	if r.Repository == "" {
		r.Repository = c.Repository()
	}
}

// SourceOf names where m's services came from: the file, or the service
// name alone.
func SourceOf(m *services.Matrix) string {
	if m.Source == "" {
		return "the service name"
	}
	return m.Source
}

// PrintJSON writes v to w as indented JSON.
func PrintJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// WriteJSON writes v to the file path as PrintJSON prints it.
func WriteJSON(path string, v any) error {
	var b bytes.Buffer
	if err := PrintJSON(&b, v); err != nil {
		return err
	}
	return os.WriteFile(path, b.Bytes(), 0o644)
}

// Count is n and noun, plural unless n is 1: "1 service", "3 services".
func Count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
