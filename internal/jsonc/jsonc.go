// Package jsonc strips // and /* */ comments from JSON-with-comments input so encoding/json can parse it.
// It is string-aware: comment markers inside JSON strings are kept. Trailing commas are not allowed.
package jsonc

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// Strip returns src with comments replaced by spaces (newlines kept, so JSON error offsets map to the same line).
func Strip(src []byte) ([]byte, error) {
	out := make([]byte, len(src))
	copy(out, src)
	const (
		normal = iota
		inString
		inLine
		inBlock
	)
	state := normal
	escaped := false
	blockStart := 0
	for i := 0; i < len(out); i++ {
		c := out[i]
		switch state {
		case normal:
			if c == '"' {
				state = inString
			} else if c == '/' && i+1 < len(out) && out[i+1] == '/' {
				state = inLine
				out[i], out[i+1] = ' ', ' '
				i++
			} else if c == '/' && i+1 < len(out) && out[i+1] == '*' {
				state = inBlock
				blockStart = i
				out[i], out[i+1] = ' ', ' '
				i++
			}
		case inString:
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				state = normal
			} else if c == '\n' {
				return nil, fmt.Errorf("jsonc: newline inside string at offset %d", i)
			}
		case inLine:
			if c == '\n' {
				state = normal
			} else {
				out[i] = ' '
			}
		case inBlock:
			if c == '*' && i+1 < len(out) && out[i+1] == '/' {
				out[i], out[i+1] = ' ', ' '
				i++
				state = normal
			} else if c != '\n' {
				out[i] = ' '
			}
		}
	}
	if state == inBlock {
		return nil, fmt.Errorf("jsonc: unterminated block comment starting at offset %d", blockStart)
	}
	if state == inString {
		return nil, errors.New("jsonc: unterminated string")
	}
	return out, nil
}

// Unmarshal strips comments and decodes into v, rejecting unknown fields.
func Unmarshal(src []byte, v any) error {
	clean, err := Strip(src)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(clean))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var se *json.SyntaxError
		if errors.As(err, &se) {
			line := 1 + bytes.Count(clean[:min(int(se.Offset), len(clean))], []byte("\n"))
			return fmt.Errorf("jsonc: line %d: %w", line, err)
		}
		return err
	}
	if dec.More() {
		return errors.New("jsonc: trailing data after the top-level value")
	}
	return nil
}
