// Package encode formats tfq Values into output representations:
// pretty JSON (default), compact JSON (-c), raw strings (-r), and HCL .tfvars (-H).
package encode

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/avinashvidyarthi/tfq/internal/value"
)

// Options controls how output is encoded.
type Options struct {
	Compact bool // -c: compact single-line JSON
	Raw     bool // -r: print strings without quotes; non-strings as JSON
	HCL     bool // -H: output as HCL .tfvars syntax
}

// Encoder writes Values to a buffered writer.
type Encoder struct {
	w    *bufio.Writer
	opts Options
	// track whether we've written the first output (for HCL we need a root map)
	first bool
}

// New creates a new Encoder.
func New(w io.Writer, opts Options) *Encoder {
	return &Encoder{w: bufio.NewWriter(w), opts: opts, first: true}
}

// Write encodes one value and writes it followed by a newline.
// For -H mode, the value must be a map/object; if not, an ErrNotMap is returned.
func (e *Encoder) Write(v value.Value) error {
	if e.opts.HCL {
		return e.writeHCL(v)
	}
	if e.opts.Raw && v.Kind == value.KindString {
		_, err := fmt.Fprintln(e.w, v.Str)
		return err
	}
	if e.opts.Compact {
		writeCompactJSON(e.w, v)
	} else {
		writePrettyJSON(e.w, v, 0)
	}
	return e.w.WriteByte('\n')
}

// Flush flushes the underlying buffered writer.
func (e *Encoder) Flush() error {
	return e.w.Flush()
}

// --- JSON encoding ----------------------------------------------------------

func writePrettyJSON(w *bufio.Writer, v value.Value, depth int) {
	indent := strings.Repeat("  ", depth)
	childIndent := strings.Repeat("  ", depth+1)

	switch v.Kind {
	case value.KindNull:
		w.WriteString("null")
	case value.KindBool:
		if v.Bool {
			w.WriteString("true")
		} else {
			w.WriteString("false")
		}
	case value.KindNumber:
		w.WriteString(formatNumber(v.Number))
	case value.KindString:
		writeJSONString(w, v.Str)
	case value.KindList:
		if len(v.List) == 0 {
			w.WriteString("[]")
			return
		}
		w.WriteString("[\n")
		for i, item := range v.List {
			w.WriteString(childIndent)
			writePrettyJSON(w, item, depth+1)
			if i < len(v.List)-1 {
				w.WriteByte(',')
			}
			w.WriteByte('\n')
		}
		w.WriteString(indent)
		w.WriteByte(']')
	case value.KindMap:
		if len(v.MapKeys) == 0 {
			w.WriteString("{}")
			return
		}
		w.WriteString("{\n")
		for i, k := range v.MapKeys {
			w.WriteString(childIndent)
			writeJSONString(w, k)
			w.WriteString(": ")
			writePrettyJSON(w, v.MapVals[k], depth+1)
			if i < len(v.MapKeys)-1 {
				w.WriteByte(',')
			}
			w.WriteByte('\n')
		}
		w.WriteString(indent)
		w.WriteByte('}')
	}
}

func writeCompactJSON(w *bufio.Writer, v value.Value) {
	switch v.Kind {
	case value.KindNull:
		w.WriteString("null")
	case value.KindBool:
		if v.Bool {
			w.WriteString("true")
		} else {
			w.WriteString("false")
		}
	case value.KindNumber:
		w.WriteString(formatNumber(v.Number))
	case value.KindString:
		writeJSONString(w, v.Str)
	case value.KindList:
		w.WriteByte('[')
		for i, item := range v.List {
			if i > 0 {
				w.WriteByte(',')
			}
			writeCompactJSON(w, item)
		}
		w.WriteByte(']')
	case value.KindMap:
		w.WriteByte('{')
		for i, k := range v.MapKeys {
			if i > 0 {
				w.WriteByte(',')
			}
			writeJSONString(w, k)
			w.WriteByte(':')
			writeCompactJSON(w, v.MapVals[k])
		}
		w.WriteByte('}')
	}
}

func writeJSONString(w *bufio.Writer, s string) {
	w.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			w.WriteString(`\"`)
		case '\\':
			w.WriteString(`\\`)
		case '\n':
			w.WriteString(`\n`)
		case '\r':
			w.WriteString(`\r`)
		case '\t':
			w.WriteString(`\t`)
		case '\b':
			w.WriteString(`\b`)
		case '\f':
			w.WriteString(`\f`)
		default:
			if r < 0x20 {
				fmt.Fprintf(w, `\u%04x`, r)
			} else {
				w.WriteRune(r)
			}
		}
	}
	w.WriteByte('"')
}

// --- HCL .tfvars encoding ---------------------------------------------------

// ErrNotMap is returned when -H is used but the output value is not a map.
type ErrNotMap struct{ Got string }

func (e *ErrNotMap) Error() string {
	return fmt.Sprintf("--hcl requires a top-level object output, got %s", e.Got)
}

func (e *Encoder) writeHCL(v value.Value) error {
	if v.Kind != value.KindMap {
		return &ErrNotMap{Got: v.TypeName()}
	}
	for _, k := range v.MapKeys {
		e.w.WriteString(hclIdent(k))
		e.w.WriteString(" = ")
		writeHCLValue(e.w, v.MapVals[k], 0)
		e.w.WriteByte('\n')
	}
	return nil
}

// hclIdent returns the key as a quoted string if it contains special chars,
// otherwise returns it bare.
func hclIdent(k string) string {
	for _, r := range k {
		if !isHCLIdentChar(r) {
			return fmt.Sprintf("%q", k)
		}
	}
	return k
}

func isHCLIdentChar(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
		(r >= '0' && r <= '9') || r == '_' || r == '-'
}

func writeHCLValue(w *bufio.Writer, v value.Value, depth int) {
	indent := strings.Repeat("  ", depth)
	childIndent := strings.Repeat("  ", depth+1)

	switch v.Kind {
	case value.KindNull:
		w.WriteString("null")
	case value.KindBool:
		if v.Bool {
			w.WriteString("true")
		} else {
			w.WriteString("false")
		}
	case value.KindNumber:
		w.WriteString(formatNumber(v.Number))
	case value.KindString:
		// HCL uses standard Go-style double-quoted strings
		writeHCLString(w, v.Str)
	case value.KindList:
		if len(v.List) == 0 {
			w.WriteString("[]")
			return
		}
		w.WriteString("[\n")
		for i, item := range v.List {
			w.WriteString(childIndent)
			writeHCLValue(w, item, depth+1)
			if i < len(v.List)-1 {
				w.WriteByte(',')
			}
			w.WriteByte('\n')
		}
		w.WriteString(indent)
		w.WriteByte(']')
	case value.KindMap:
		if len(v.MapKeys) == 0 {
			w.WriteString("{}")
			return
		}
		w.WriteString("{\n")
		for _, k := range v.MapKeys {
			w.WriteString(childIndent)
			w.WriteString(hclIdent(k))
			w.WriteString(" = ")
			writeHCLValue(w, v.MapVals[k], depth+1)
			w.WriteByte('\n')
		}
		w.WriteString(indent)
		w.WriteByte('}')
	}
}

func writeHCLString(w *bufio.Writer, s string) {
	w.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			w.WriteString(`\"`)
		case '\\':
			w.WriteString(`\\`)
		case '\n':
			w.WriteString(`\n`)
		case '\r':
			w.WriteString(`\r`)
		case '\t':
			w.WriteString(`\t`)
		case '$':
			// Escape interpolation sequences in HCL
			w.WriteString(`$$`)
		default:
			w.WriteRune(r)
		}
	}
	w.WriteByte('"')
}

// --- Number formatting ------------------------------------------------------

func formatNumber(f float64) string {
	if math.IsNaN(f) {
		return "null" // JSON has no NaN
	}
	if math.IsInf(f, 1) {
		return "1e308"
	}
	if math.IsInf(f, -1) {
		return "-1e308"
	}
	// Use integer form when safe
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		return strconv.FormatInt(int64(f), 10)
	}
	return strconv.FormatFloat(f, 'g', 17, 64)
}
