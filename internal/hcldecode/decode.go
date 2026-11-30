// Package hcldecode converts HCL .tfvars files into tfq's internal value model.
package hcldecode

import (
	"fmt"
	"io"
	"os"

	"github.com/avinashvidyarthi/tfq/internal/value"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// DecodeFile reads a .tfvars file from disk and returns its root map Value.
// Exit-code 1 semantics: I/O errors and HCL syntax errors are both returned here.
func DecodeFile(path string) (value.Value, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return value.Null(), fmt.Errorf("reading %s: %w", path, err)
	}
	return DecodeBytes(src, path)
}

// DecodeReader reads .tfvars content from an io.Reader (e.g. stdin).
func DecodeReader(r io.Reader, filename string) (value.Value, error) {
	src, err := io.ReadAll(r)
	if err != nil {
		return value.Null(), fmt.Errorf("reading %s: %w", filename, err)
	}
	return DecodeBytes(src, filename)
}

// DecodeBytes parses raw HCL .tfvars bytes and returns a root map Value.
func DecodeBytes(src []byte, filename string) (value.Value, error) {
	file, diags := hclsyntax.ParseConfig(src, filename, hcl.Pos{Line: 1, Column: 1})
	if diags.HasErrors() {
		return value.Null(), fmt.Errorf("HCL parse error in %s: %s", filename, diags.Error())
	}

	body, ok := file.Body.(*hclsyntax.Body)
	if !ok {
		return value.Null(), fmt.Errorf("unexpected HCL body type in %s", filename)
	}

	return decodeBody(body)
}

// MergeFiles decodes multiple .tfvars files and merges them left-to-right
// (later files override earlier top-level keys), mirroring Terraform precedence.
func MergeFiles(paths []string) (value.Value, error) {
	result := value.EmptyMap()
	for _, path := range paths {
		v, err := DecodeFile(path)
		if err != nil {
			return value.Null(), err
		}
		result = shallowMerge(result, v)
	}
	return result, nil
}

// shallowMerge merges src keys into dst, with src overriding on conflicts.
func shallowMerge(dst, src value.Value) value.Value {
	// Clone dst keys/vals
	keys := make([]string, len(dst.MapKeys))
	copy(keys, dst.MapKeys)
	vals := make(map[string]value.Value, len(dst.MapVals))
	for k, v := range dst.MapVals {
		vals[k] = v
	}

	for _, k := range src.MapKeys {
		if _, exists := vals[k]; !exists {
			keys = append(keys, k)
		}
		vals[k] = src.MapVals[k]
	}
	return value.MapVal(keys, vals)
}

// decodeBody converts an hclsyntax.Body (a .tfvars file body) into a map Value.
func decodeBody(body *hclsyntax.Body) (value.Value, error) {
	keys := make([]string, 0, len(body.Attributes))
	vals := make(map[string]value.Value, len(body.Attributes))

	// hclsyntax.Body.Attributes is a map; we need stable ordering.
	// Build an ordered list from the source positions.
	attrs := make([]attrEntry, 0, len(body.Attributes))
	for name, a := range body.Attributes {
		attrs = append(attrs, attrEntry{name, a.Expr})
	}
	// Sort by source position for deterministic output.
	sortAttrsByPos(attrs)

	for _, a := range attrs {
		v, err := decodeExpr(a.expr)
		if err != nil {
			return value.Null(), err
		}
		keys = append(keys, a.name)
		vals[a.name] = v
	}

	return value.MapVal(keys, vals), nil
}

func decodeExpr(expr hclsyntax.Expression) (value.Value, error) {
	val, diags := expr.Value(nil)
	if diags.HasErrors() {
		return value.Null(), fmt.Errorf("evaluating expression: %s", diags.Error())
	}
	return fromCty(val)
}

// fromCty converts a cty.Value into tfq's value model.
func fromCty(v cty.Value) (value.Value, error) {
	if v.IsNull() {
		return value.Null(), nil
	}
	if !v.IsKnown() {
		return value.Null(), fmt.Errorf("unknown cty value (dynamic type not supported in .tfvars)")
	}

	ty := v.Type()

	switch {
	case ty == cty.Bool:
		return value.BoolVal(v.True()), nil

	case ty == cty.Number:
		bf := v.AsBigFloat()
		f64, _ := bf.Float64()
		return value.NumberVal(f64), nil

	case ty == cty.String:
		return value.StringVal(v.AsString()), nil

	case ty.IsListType() || ty.IsTupleType() || ty.IsSetType():
		var items []value.Value
		for it := v.ElementIterator(); it.Next(); {
			_, elem := it.Element()
			item, err := fromCty(elem)
			if err != nil {
				return value.Null(), err
			}
			items = append(items, item)
		}
		if items == nil {
			items = []value.Value{}
		}
		return value.ListVal(items), nil

	case ty.IsMapType() || ty.IsObjectType():
		var keys []string
		vals := map[string]value.Value{}
		for it := v.ElementIterator(); it.Next(); {
			kv, elem := it.Element()
			k := kv.AsString()
			mv, err := fromCty(elem)
			if err != nil {
				return value.Null(), err
			}
			keys = append(keys, k)
			vals[k] = mv
		}
		if keys == nil {
			keys = []string{}
		}
		return value.MapVal(keys, vals), nil

	default:
		return value.Null(), fmt.Errorf("unsupported cty type: %s", ty.FriendlyName())
	}
}

// attrEntry holds a name/expression pair for sorting.
type attrEntry struct {
	name string
	expr hclsyntax.Expression
}

// sortAttrsByPos sorts attributes by their source range start position.
func sortAttrsByPos(attrs []attrEntry) {
	less := func(i, j int) bool {
		ri := attrs[i].expr.StartRange()
		rj := attrs[j].expr.StartRange()
		if ri.Start.Line != rj.Start.Line {
			return ri.Start.Line < rj.Start.Line
		}
		return ri.Start.Column < rj.Start.Column
	}
	// Simple insertion sort (attribute counts are small).
	for i := 1; i < len(attrs); i++ {
		for j := i; j > 0 && less(j, j-1); j-- {
			attrs[j], attrs[j-1] = attrs[j-1], attrs[j]
		}
	}
}
