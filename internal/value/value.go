// Package value defines the internal value model used throughout tfq.
// All HCL .tfvars types are decoded into these Go types.
package value

import "fmt"

// Kind enumerates the possible value kinds.
type Kind int

const (
	KindNull Kind = iota
	KindBool
	KindNumber
	KindString
	KindList
	KindMap
)

// Value is the core sum type that every value in tfq is represented as.
// It is intentionally a plain Go struct (no interfaces) for performance and
// easy deep-copying.
type Value struct {
	Kind Kind

	// KindBool
	Bool bool

	// KindNumber — stored as float64; integer .tfvars values decode cleanly.
	Number float64

	// KindString
	Str string

	// KindList — ordered slice of Values.
	List []Value

	// KindMap — insertion-ordered map (keys slice keeps insertion order).
	MapKeys []string
	MapVals map[string]Value
}

// --- Constructors -----------------------------------------------------------

// Null returns the null Value.
func Null() Value { return Value{Kind: KindNull} }

// Bool returns a boolean Value.
func BoolVal(b bool) Value { return Value{Kind: KindBool, Bool: b} }

// Number returns a numeric Value.
func NumberVal(f float64) Value { return Value{Kind: KindNumber, Number: f} }

// String returns a string Value.
func StringVal(s string) Value { return Value{Kind: KindString, Str: s} }

// List returns a list Value.
func ListVal(items []Value) Value {
	if items == nil {
		items = []Value{}
	}
	return Value{Kind: KindList, List: items}
}

// Map returns a map Value from parallel keys/values slices (preserves order).
func MapVal(keys []string, vals map[string]Value) Value {
	if keys == nil {
		keys = []string{}
	}
	if vals == nil {
		vals = map[string]Value{}
	}
	return Value{Kind: KindMap, MapKeys: keys, MapVals: vals}
}

// EmptyMap returns an empty map Value.
func EmptyMap() Value {
	return MapVal([]string{}, map[string]Value{})
}

// --- Helpers ----------------------------------------------------------------

// IsFalsy returns true if the value is null or boolean false (jq semantics).
func (v Value) IsFalsy() bool {
	return v.Kind == KindNull || (v.Kind == KindBool && !v.Bool)
}

// IsTruthy is the negation of IsFalsy.
func (v Value) IsTruthy() bool { return !v.IsFalsy() }

// TypeName returns the jq-style type name string for the value.
func (v Value) TypeName() string {
	switch v.Kind {
	case KindNull:
		return "null"
	case KindBool:
		return "boolean"
	case KindNumber:
		return "number"
	case KindString:
		return "string"
	case KindList:
		return "array"
	case KindMap:
		return "object"
	default:
		return "unknown"
	}
}

// Equal performs deep equality comparison between two Values.
func Equal(a, b Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case KindNull:
		return true
	case KindBool:
		return a.Bool == b.Bool
	case KindNumber:
		return a.Number == b.Number
	case KindString:
		return a.Str == b.Str
	case KindList:
		if len(a.List) != len(b.List) {
			return false
		}
		for i := range a.List {
			if !Equal(a.List[i], b.List[i]) {
				return false
			}
		}
		return true
	case KindMap:
		if len(a.MapKeys) != len(b.MapKeys) {
			return false
		}
		for _, k := range a.MapKeys {
			bv, ok := b.MapVals[k]
			if !ok {
				return false
			}
			if !Equal(a.MapVals[k], bv) {
				return false
			}
		}
		return true
	}
	return false
}

// DeepCopy returns a full deep copy of the value.
func DeepCopy(v Value) Value {
	switch v.Kind {
	case KindList:
		copied := make([]Value, len(v.List))
		for i, item := range v.List {
			copied[i] = DeepCopy(item)
		}
		return ListVal(copied)
	case KindMap:
		keys := make([]string, len(v.MapKeys))
		copy(keys, v.MapKeys)
		vals := make(map[string]Value, len(v.MapVals))
		for k, mv := range v.MapVals {
			vals[k] = DeepCopy(mv)
		}
		return MapVal(keys, vals)
	default:
		return v
	}
}

// String implements fmt.Stringer for debug purposes.
func (v Value) String() string {
	switch v.Kind {
	case KindNull:
		return "null"
	case KindBool:
		if v.Bool {
			return "true"
		}
		return "false"
	case KindNumber:
		return fmt.Sprintf("%g", v.Number)
	case KindString:
		return fmt.Sprintf("%q", v.Str)
	case KindList:
		return fmt.Sprintf("<list len=%d>", len(v.List))
	case KindMap:
		return fmt.Sprintf("<map len=%d>", len(v.MapKeys))
	}
	return "<unknown>"
}

// Compare compares two Values for ordering (used by sort_by, min, max, etc.).
// Returns -1, 0, or 1. Mixed-type comparison follows jq ordering:
// null < false < true < numbers < strings < arrays < objects.
func Compare(a, b Value) (int, error) {
	if a.Kind != b.Kind {
		return kindOrder(a.Kind) - kindOrder(b.Kind), nil
	}
	switch a.Kind {
	case KindNull:
		return 0, nil
	case KindBool:
		if a.Bool == b.Bool {
			return 0, nil
		}
		if !a.Bool {
			return -1, nil
		}
		return 1, nil
	case KindNumber:
		if a.Number < b.Number {
			return -1, nil
		}
		if a.Number > b.Number {
			return 1, nil
		}
		return 0, nil
	case KindString:
		if a.Str < b.Str {
			return -1, nil
		}
		if a.Str > b.Str {
			return 1, nil
		}
		return 0, nil
	default:
		return 0, fmt.Errorf("cannot compare values of type %s", a.TypeName())
	}
}

func kindOrder(k Kind) int {
	switch k {
	case KindNull:
		return 0
	case KindBool:
		return 1
	case KindNumber:
		return 3
	case KindString:
		return 4
	case KindList:
		return 5
	case KindMap:
		return 6
	default:
		return -1
	}
}
