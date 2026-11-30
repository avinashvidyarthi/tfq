package eval

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/avinashvidyarthi/tfq/internal/query"
	"github.com/avinashvidyarthi/tfq/internal/value"
)

// evalCall dispatches builtin function calls.
func (ctx *evalCtx) evalCall(n query.Call, input value.Value, emit func(value.Value) error) error {
	switch n.Name {

	// --- Type & identity ---
	case "type":
		return emit(value.StringVal(input.TypeName()))

	case "length":
		return ctx.builtinLength(input, emit)

	case "utf8bytelength":
		if input.Kind != value.KindString {
			return &EvalError{Msg: "utf8bytelength requires a string"}
		}
		return emit(value.NumberVal(float64(len(input.Str))))

	case "keys":
		return ctx.builtinKeys(input, emit)

	case "keys_unsorted":
		return ctx.builtinKeysUnsorted(input, emit)

	case "values":
		return ctx.builtinValues(input, emit)

	case "has":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "has/1 requires exactly one argument"}
		}
		return ctx.builtinHas(n.Args[0], input, emit)

	case "in":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "in/1 requires one argument"}
		}
		return ctx.builtinIn(n.Args[0], input, emit)

	case "contains":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "contains/1 requires one argument"}
		}
		return ctx.builtinContains(n.Args[0], input, emit)

	case "inside":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "inside/1 requires one argument"}
		}
		return ctx.builtinInside(n.Args[0], input, emit)

	// --- Conversion ---
	case "tostring":
		return ctx.builtinTostring(input, emit)

	case "tonumber":
		return ctx.builtinTonumber(input, emit)

	case "ascii_downcase":
		if input.Kind != value.KindString {
			return &EvalError{Msg: "ascii_downcase requires a string"}
		}
		return emit(value.StringVal(strings.ToLower(input.Str)))

	case "ascii_upcase":
		if input.Kind != value.KindString {
			return &EvalError{Msg: "ascii_upcase requires a string"}
		}
		return emit(value.StringVal(strings.ToUpper(input.Str)))

	case "ltrimstr":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "ltrimstr/1 requires one argument"}
		}
		return ctx.builtinTrimStr(n.Args[0], input, emit, true, false)

	case "rtrimstr":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "rtrimstr/1 requires one argument"}
		}
		return ctx.builtinTrimStr(n.Args[0], input, emit, false, true)

	case "startswith":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "startswith/1 requires one argument"}
		}
		return ctx.builtinStrTest(n.Args[0], input, emit, strings.HasPrefix)

	case "endswith":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "endswith/1 requires one argument"}
		}
		return ctx.builtinStrTest(n.Args[0], input, emit, strings.HasSuffix)

	case "split":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "split/1 requires one argument"}
		}
		return ctx.builtinSplit(n.Args[0], input, emit)

	case "join":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "join/1 requires one argument"}
		}
		return ctx.builtinJoin(n.Args[0], input, emit)

	case "test":
		if len(n.Args) < 1 {
			return &EvalError{Msg: "test/1 requires at least one argument"}
		}
		return ctx.builtinTest(n.Args, input, emit)

	case "ascii":
		if input.Kind != value.KindNumber {
			return &EvalError{Msg: "implode/explode require a number/array"}
		}
		return emit(value.StringVal(string(rune(int(input.Number)))))

	case "explode":
		if input.Kind != value.KindString {
			return &EvalError{Msg: "explode requires a string"}
		}
		runes := []rune(input.Str)
		items := make([]value.Value, len(runes))
		for i, r := range runes {
			items[i] = value.NumberVal(float64(r))
		}
		return emit(value.ListVal(items))

	case "implode":
		if input.Kind != value.KindList {
			return &EvalError{Msg: "implode requires an array"}
		}
		var sb strings.Builder
		for _, item := range input.List {
			if item.Kind != value.KindNumber {
				return &EvalError{Msg: "implode requires an array of numbers"}
			}
			sb.WriteRune(rune(int(item.Number)))
		}
		return emit(value.StringVal(sb.String()))

	case "tojson":
		return ctx.builtinTojson(input, emit)

	case "fromjson":
		return ctx.builtinFromjson(input, emit)

	// --- Array operations ---
	case "map":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "map/1 requires one argument"}
		}
		return ctx.builtinMap(n.Args[0], input, emit)

	case "map_values":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "map_values/1 requires one argument"}
		}
		return ctx.builtinMapValues(n.Args[0], input, emit)

	case "select":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "select/1 requires one argument"}
		}
		return ctx.builtinSelect(n.Args[0], input, emit)

	case "empty":
		return &emptySignal{}

	case "error":
		if len(n.Args) == 0 {
			msg := input.TypeName()
			if input.Kind == value.KindString {
				msg = input.Str
			}
			return &EvalError{Msg: msg}
		}
		return ctx.eval(n.Args[0], input, func(v value.Value) error {
			msg := v.TypeName()
			if v.Kind == value.KindString {
				msg = v.Str
			}
			return &EvalError{Msg: msg}
		})

	case "add":
		return ctx.builtinAdd(input, emit)

	case "any":
		return ctx.builtinAny(n, input, emit)

	case "all":
		return ctx.builtinAll(n, input, emit)

	case "flatten":
		depth := -1
		if len(n.Args) == 1 {
			if err := ctx.eval(n.Args[0], input, func(v value.Value) error {
				if v.Kind != value.KindNumber {
					return &EvalError{Msg: "flatten depth must be a number"}
				}
				depth = int(v.Number)
				return nil
			}); err != nil {
				return err
			}
		}
		if input.Kind != value.KindList {
			return &EvalError{Msg: "flatten requires an array"}
		}
		return emit(flattenList(input.List, depth))

	case "range":
		return ctx.builtinRange(n, input, emit)

	case "first":
		if len(n.Args) == 1 {
			var got value.Value
			found := false
			err := ctx.eval(n.Args[0], input, func(v value.Value) error {
				if !found {
					got = v
					found = true
				}
				return &breakSignal{label: "__first__"}
			})
			if err != nil {
				var bs *breakSignal
				if isBreak(err, &bs) && bs.label == "__first__" {
					// expected
				} else if err != nil {
					return err
				}
			}
			if !found {
				return &emptySignal{}
			}
			return emit(got)
		}
		// first without args: first element of array
		if input.Kind != value.KindList || len(input.List) == 0 {
			return &emptySignal{}
		}
		return emit(input.List[0])

	case "last":
		if len(n.Args) == 1 {
			var got value.Value
			found := false
			if err := ctx.eval(n.Args[0], input, func(v value.Value) error {
				got = v
				found = true
				return nil
			}); err != nil {
				return err
			}
			if !found {
				return &emptySignal{}
			}
			return emit(got)
		}
		if input.Kind != value.KindList || len(input.List) == 0 {
			return &emptySignal{}
		}
		return emit(input.List[len(input.List)-1])

	case "nth":
		if len(n.Args) < 1 {
			return &EvalError{Msg: "nth requires at least one argument"}
		}
		return ctx.builtinNth(n, input, emit)

	case "reverse":
		if input.Kind != value.KindList {
			return &EvalError{Msg: "reverse requires an array"}
		}
		rev := make([]value.Value, len(input.List))
		for i, v := range input.List {
			rev[len(input.List)-1-i] = v
		}
		return emit(value.ListVal(rev))

	case "unique":
		if input.Kind != value.KindList {
			return &EvalError{Msg: "unique requires an array"}
		}
		return emit(uniqueValues(input.List, func(v value.Value) (value.Value, error) { return v, nil }))

	case "unique_by":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "unique_by/1 requires one argument"}
		}
		return ctx.builtinUniqueBy(n.Args[0], input, emit)

	case "group_by":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "group_by/1 requires one argument"}
		}
		return ctx.builtinGroupBy(n.Args[0], input, emit)

	case "sort":
		if input.Kind != value.KindList {
			return &EvalError{Msg: "sort requires an array"}
		}
		items := make([]value.Value, len(input.List))
		copy(items, input.List)
		if err := sortValues(items, func(v value.Value) (value.Value, error) { return v, nil }); err != nil {
			return err
		}
		return emit(value.ListVal(items))

	case "sort_by":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "sort_by/1 requires one argument"}
		}
		return ctx.builtinSortBy(n.Args[0], input, emit)

	case "min":
		return ctx.builtinMinMax(input, false, nil, emit)

	case "max":
		return ctx.builtinMinMax(input, true, nil, emit)

	case "min_by":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "min_by/1 requires one argument"}
		}
		return ctx.builtinMinMax(input, false, n.Args[0], emit)

	case "max_by":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "max_by/1 requires one argument"}
		}
		return ctx.builtinMinMax(input, true, n.Args[0], emit)

	// --- Object operations ---
	case "to_entries":
		return ctx.builtinToEntries(input, emit)

	case "from_entries":
		return ctx.builtinFromEntries(input, emit)

	case "with_entries":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "with_entries/1 requires one argument"}
		}
		return ctx.builtinWithEntries(n.Args[0], input, emit)

	case "del":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "del/1 requires one argument"}
		}
		return ctx.evalDel(query.Del{Path: n.Args[0]}, input, emit)

	case "getpath":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "getpath/1 requires one argument"}
		}
		return ctx.builtinGetpath(n.Args[0], input, emit)

	case "setpath":
		if len(n.Args) != 2 {
			return &EvalError{Msg: "setpath/2 requires two arguments"}
		}
		return ctx.builtinSetpath(n.Args[0], n.Args[1], input, emit)

	case "delpaths":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "delpaths/1 requires one argument"}
		}
		return ctx.builtinDelpaths(n.Args[0], input, emit)

	case "paths":
		return ctx.builtinPaths(n, input, emit)

	case "leaf_paths":
		return ctx.builtinLeafPaths(input, emit)

	// --- Math ---
	case "floor":
		return ctx.builtinMathF(input, emit, math.Floor)
	case "ceil":
		return ctx.builtinMathF(input, emit, math.Ceil)
	case "round":
		return ctx.builtinMathF(input, emit, math.Round)
	case "fabs":
		return ctx.builtinMathF(input, emit, math.Abs)
	case "sqrt":
		return ctx.builtinMathF(input, emit, math.Sqrt)
	case "pow":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "pow/1 requires one argument"}
		}
		return ctx.builtinMath2(n.Args[0], input, emit, math.Pow)
	case "log":
		return ctx.builtinMathF(input, emit, math.Log)
	case "log2":
		return ctx.builtinMathF(input, emit, math.Log2)
	case "log10":
		return ctx.builtinMathF(input, emit, math.Log10)
	case "exp":
		return ctx.builtinMathF(input, emit, math.Exp)
	case "exp2":
		return ctx.builtinMathF(input, emit, math.Exp2)
	case "exp10":
		return ctx.builtinMathF(input, emit, func(x float64) float64 { return math.Pow(10, x) })
	case "nan":
		return emit(value.NumberVal(math.NaN()))
	case "infinite":
		return emit(value.NumberVal(math.Inf(1)))
	case "isinfinite":
		if input.Kind != value.KindNumber {
			return emit(value.BoolVal(false))
		}
		return emit(value.BoolVal(math.IsInf(input.Number, 0)))
	case "isnan":
		if input.Kind != value.KindNumber {
			return emit(value.BoolVal(false))
		}
		return emit(value.BoolVal(math.IsNaN(input.Number)))
	case "isnormal":
		if input.Kind != value.KindNumber {
			return emit(value.BoolVal(false))
		}
		return emit(value.BoolVal(!math.IsInf(input.Number, 0) && !math.IsNaN(input.Number) && input.Number != 0))
	case "isfinite":
		if input.Kind != value.KindNumber {
			return emit(value.BoolVal(false))
		}
		return emit(value.BoolVal(!math.IsInf(input.Number, 0) && !math.IsNaN(input.Number)))

	case "infinite_range":
		return ctx.builtinInfiniteRange(input, emit)

	case "not":
		return emit(value.BoolVal(input.IsFalsy()))

	// Type-filter builtins (jq: values | strings, arrays, ...)
	case "nulls":
		if input.Kind == value.KindNull {
			return emit(input)
		}
		return nil
	case "booleans":
		if input.Kind == value.KindBool {
			return emit(input)
		}
		return nil
	case "numbers":
		if input.Kind == value.KindNumber {
			return emit(input)
		}
		return nil
	case "strings":
		if input.Kind == value.KindString {
			return emit(input)
		}
		return nil
	case "arrays":
		if input.Kind == value.KindList {
			return emit(input)
		}
		return nil
	case "objects":
		if input.Kind == value.KindMap {
			return emit(input)
		}
		return nil
	case "iterables":
		switch input.Kind {
		case value.KindList, value.KindMap:
			return emit(input)
		}
		return nil
	case "scalars":
		switch input.Kind {
		case value.KindNull, value.KindBool, value.KindNumber, value.KindString:
			return emit(input)
		}
		return nil

	case "null":
		return emit(value.Null())

	case "true":
		return emit(value.BoolVal(true))

	case "false":
		return emit(value.BoolVal(false))

	case "recurse":
		return ctx.builtinRecurse(n, input, emit)

	case "walk":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "walk/1 requires one argument"}
		}
		return ctx.builtinWalk(n.Args[0], input, emit)

	case "env":
		return emit(value.EmptyMap()) // No env access in tfq

	case "input", "inputs":
		return &EvalError{Msg: fmt.Sprintf("%s is not supported in tfq", n.Name)}

	case "debug":
		// Pass-through, ignore debug output for now
		return emit(input)

	case "path":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "path/1 requires one argument"}
		}
		return ctx.builtinPath(n.Args[0], input, emit)

	case "indices", "index", "rindex":
		if len(n.Args) != 1 {
			return &EvalError{Msg: n.Name + "/1 requires one argument"}
		}
		return ctx.builtinIndices(n.Name, n.Args[0], input, emit)

	case "limit":
		if len(n.Args) != 2 {
			return &EvalError{Msg: "limit/2 requires two arguments"}
		}
		return ctx.builtinLimit(n.Args[0], n.Args[1], input, emit)

	case "until":
		if len(n.Args) != 2 {
			return &EvalError{Msg: "until/2 requires two arguments"}
		}
		return ctx.builtinUntil(n.Args[0], n.Args[1], input, emit)

	case "while":
		if len(n.Args) != 2 {
			return &EvalError{Msg: "while/2 requires two arguments"}
		}
		return ctx.builtinWhile(n.Args[0], n.Args[1], input, emit)

	case "repeat":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "repeat/1 requires one argument"}
		}
		return ctx.builtinRepeat(n.Args[0], input, emit)

	case "trim", "lstrip", "rstrip":
		if input.Kind != value.KindString {
			return &EvalError{Msg: n.Name + " requires a string"}
		}
		switch n.Name {
		case "trim":
			return emit(value.StringVal(strings.TrimSpace(input.Str)))
		case "lstrip":
			return emit(value.StringVal(strings.TrimLeftFunc(input.Str, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' })))
		case "rstrip":
			return emit(value.StringVal(strings.TrimRightFunc(input.Str, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' })))
		}

	case "gsub", "sub":
		if len(n.Args) < 2 {
			return &EvalError{Msg: n.Name + " requires at least 2 arguments"}
		}
		return ctx.builtinSub(n.Name == "gsub", n.Args, input, emit)

	case "scan":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "scan/1 requires one argument"}
		}
		return ctx.builtinScan(n.Args[0], input, emit)

	case "splits":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "splits/1 requires one argument"}
		}
		return ctx.builtinSplits(n.Args[0], input, emit)

	case "isvalid":
		if len(n.Args) != 1 {
			return &EvalError{Msg: "isvalid/1 requires one argument"}
		}
		valid := true
		err := ctx.eval(n.Args[0], input, func(_ value.Value) error { return nil })
		if err != nil {
			valid = false
		}
		return emit(value.BoolVal(valid))

	case "modulemeta":
		return &EvalError{Msg: "modulemeta is not supported in tfq"}

	case "builtins":
		return ctx.builtinBuiltins(emit)

	default:
		return &EvalError{Msg: fmt.Sprintf("unknown builtin: %s/%d", n.Name, len(n.Args))}
	}
	return nil
}

// --- Individual builtin implementations ------------------------------------

func (ctx *evalCtx) builtinLength(input value.Value, emit func(value.Value) error) error {
	switch input.Kind {
	case value.KindNull:
		return emit(value.NumberVal(0))
	case value.KindString:
		return emit(value.NumberVal(float64(len([]rune(input.Str)))))
	case value.KindList:
		return emit(value.NumberVal(float64(len(input.List))))
	case value.KindMap:
		return emit(value.NumberVal(float64(len(input.MapKeys))))
	case value.KindNumber:
		return emit(value.NumberVal(math.Abs(input.Number)))
	case value.KindBool:
		return &EvalError{Msg: "boolean has no length"}
	}
	return &EvalError{Msg: "unsupported type for length"}
}

func (ctx *evalCtx) builtinKeys(input value.Value, emit func(value.Value) error) error {
	switch input.Kind {
	case value.KindMap:
		sorted := make([]string, len(input.MapKeys))
		copy(sorted, input.MapKeys)
		sort.Strings(sorted)
		items := make([]value.Value, len(sorted))
		for i, k := range sorted {
			items[i] = value.StringVal(k)
		}
		return emit(value.ListVal(items))
	case value.KindList:
		items := make([]value.Value, len(input.List))
		for i := range input.List {
			items[i] = value.NumberVal(float64(i))
		}
		return emit(value.ListVal(items))
	}
	return &EvalError{Msg: fmt.Sprintf("keys requires object or array, got %s", input.TypeName())}
}

func (ctx *evalCtx) builtinKeysUnsorted(input value.Value, emit func(value.Value) error) error {
	switch input.Kind {
	case value.KindMap:
		items := make([]value.Value, len(input.MapKeys))
		for i, k := range input.MapKeys {
			items[i] = value.StringVal(k)
		}
		return emit(value.ListVal(items))
	case value.KindList:
		items := make([]value.Value, len(input.List))
		for i := range input.List {
			items[i] = value.NumberVal(float64(i))
		}
		return emit(value.ListVal(items))
	}
	return &EvalError{Msg: "keys_unsorted requires object or array"}
}

func (ctx *evalCtx) builtinValues(input value.Value, emit func(value.Value) error) error {
	switch input.Kind {
	case value.KindMap:
		items := make([]value.Value, len(input.MapKeys))
		for i, k := range input.MapKeys {
			items[i] = input.MapVals[k]
		}
		return emit(value.ListVal(items))
	case value.KindList:
		return emit(input)
	}
	return &EvalError{Msg: "values requires object or array"}
}

func (ctx *evalCtx) builtinHas(argNode query.Node, input value.Value, emit func(value.Value) error) error {
	return ctx.eval(argNode, input, func(arg value.Value) error {
		switch input.Kind {
		case value.KindMap:
			if arg.Kind != value.KindString {
				return &EvalError{Msg: "has/1 key must be a string for objects"}
			}
			_, ok := input.MapVals[arg.Str]
			return emit(value.BoolVal(ok))
		case value.KindList:
			if arg.Kind != value.KindNumber {
				return &EvalError{Msg: "has/1 key must be a number for arrays"}
			}
			idx := int(arg.Number)
			return emit(value.BoolVal(idx >= 0 && idx < len(input.List)))
		}
		return &EvalError{Msg: fmt.Sprintf("has/1 not supported on %s", input.TypeName())}
	})
}

func (ctx *evalCtx) builtinIn(argNode query.Node, input value.Value, emit func(value.Value) error) error {
	return ctx.eval(argNode, input, func(container value.Value) error {
		switch container.Kind {
		case value.KindMap:
			if input.Kind != value.KindString {
				return &EvalError{Msg: "in/1: key must be string for object"}
			}
			_, ok := container.MapVals[input.Str]
			return emit(value.BoolVal(ok))
		case value.KindList:
			if input.Kind != value.KindNumber {
				return &EvalError{Msg: "in/1: key must be number for array"}
			}
			idx := int(input.Number)
			return emit(value.BoolVal(idx >= 0 && idx < len(container.List)))
		}
		return &EvalError{Msg: "in/1 requires object or array argument"}
	})
}

func (ctx *evalCtx) builtinContains(argNode query.Node, input value.Value, emit func(value.Value) error) error {
	return ctx.eval(argNode, input, func(arg value.Value) error {
		return emit(value.BoolVal(containsValue(input, arg)))
	})
}

func containsValue(container, sub value.Value) bool {
	if container.Kind != sub.Kind {
		return false
	}
	switch container.Kind {
	case value.KindNull:
		return true
	case value.KindBool:
		return container.Bool == sub.Bool
	case value.KindNumber:
		return container.Number == sub.Number
	case value.KindString:
		return strings.Contains(container.Str, sub.Str)
	case value.KindList:
		for _, si := range sub.List {
			found := false
			for _, ci := range container.List {
				if containsValue(ci, si) {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	case value.KindMap:
		for _, k := range sub.MapKeys {
			cv, ok := container.MapVals[k]
			if !ok {
				return false
			}
			if !containsValue(cv, sub.MapVals[k]) {
				return false
			}
		}
		return true
	}
	return false
}

func (ctx *evalCtx) builtinInside(argNode query.Node, input value.Value, emit func(value.Value) error) error {
	return ctx.eval(argNode, input, func(container value.Value) error {
		return emit(value.BoolVal(containsValue(container, input)))
	})
}

func (ctx *evalCtx) builtinTostring(input value.Value, emit func(value.Value) error) error {
	if input.Kind == value.KindString {
		return emit(input)
	}
	// Encode as JSON
	var sb strings.Builder
	encodeJSON(&sb, input, false, 0)
	return emit(value.StringVal(sb.String()))
}

func (ctx *evalCtx) builtinTonumber(input value.Value, emit func(value.Value) error) error {
	switch input.Kind {
	case value.KindNumber:
		return emit(input)
	case value.KindString:
		f, err := strconv.ParseFloat(input.Str, 64)
		if err != nil {
			return &EvalError{Msg: fmt.Sprintf("cannot convert %q to number", input.Str)}
		}
		return emit(value.NumberVal(f))
	}
	return &EvalError{Msg: fmt.Sprintf("cannot convert %s to number", input.TypeName())}
}

func (ctx *evalCtx) builtinTrimStr(argNode query.Node, input value.Value, emit func(value.Value) error, left, right bool) error {
	if input.Kind != value.KindString {
		return emit(input)
	}
	return ctx.eval(argNode, input, func(prefix value.Value) error {
		if prefix.Kind != value.KindString {
			return emit(input)
		}
		s := input.Str
		if left {
			s = strings.TrimPrefix(s, prefix.Str)
		}
		if right {
			s = strings.TrimSuffix(s, prefix.Str)
		}
		return emit(value.StringVal(s))
	})
}

func (ctx *evalCtx) builtinStrTest(argNode query.Node, input value.Value, emit func(value.Value) error, fn func(string, string) bool) error {
	if input.Kind != value.KindString {
		return &EvalError{Msg: "string operation requires a string input"}
	}
	return ctx.eval(argNode, input, func(arg value.Value) error {
		if arg.Kind != value.KindString {
			return &EvalError{Msg: "string operation requires a string argument"}
		}
		return emit(value.BoolVal(fn(input.Str, arg.Str)))
	})
}

func (ctx *evalCtx) builtinSplit(argNode query.Node, input value.Value, emit func(value.Value) error) error {
	if input.Kind != value.KindString {
		return &EvalError{Msg: "split requires a string"}
	}
	return ctx.eval(argNode, input, func(sep value.Value) error {
		if sep.Kind != value.KindString {
			return &EvalError{Msg: "split separator must be a string"}
		}
		parts := strings.Split(input.Str, sep.Str)
		items := make([]value.Value, len(parts))
		for i, p := range parts {
			items[i] = value.StringVal(p)
		}
		return emit(value.ListVal(items))
	})
}

func (ctx *evalCtx) builtinJoin(argNode query.Node, input value.Value, emit func(value.Value) error) error {
	if input.Kind != value.KindList {
		return &EvalError{Msg: "join requires an array"}
	}
	return ctx.eval(argNode, input, func(sep value.Value) error {
		if sep.Kind != value.KindString {
			return &EvalError{Msg: "join separator must be a string"}
		}
		var parts []string
		for _, item := range input.List {
			switch item.Kind {
			case value.KindString:
				parts = append(parts, item.Str)
			case value.KindNull:
				parts = append(parts, "")
			case value.KindBool:
				if item.Bool {
					parts = append(parts, "true")
				} else {
					parts = append(parts, "false")
				}
			case value.KindNumber:
				parts = append(parts, formatNumber(item.Number))
			default:
				var sb strings.Builder
				encodeJSON(&sb, item, false, 0)
				parts = append(parts, sb.String())
			}
		}
		return emit(value.StringVal(strings.Join(parts, sep.Str)))
	})
}

func (ctx *evalCtx) builtinMap(argNode query.Node, input value.Value, emit func(value.Value) error) error {
	if input.Kind != value.KindList {
		return &EvalError{Msg: "map requires an array"}
	}
	var items []value.Value
	for _, item := range input.List {
		if err := ctx.eval(argNode, item, func(v value.Value) error {
			items = append(items, v)
			return nil
		}); err != nil {
			return err
		}
	}
	if items == nil {
		items = []value.Value{}
	}
	return emit(value.ListVal(items))
}

func (ctx *evalCtx) builtinMapValues(argNode query.Node, input value.Value, emit func(value.Value) error) error {
	switch input.Kind {
	case value.KindList:
		items := make([]value.Value, 0, len(input.List))
		for _, item := range input.List {
			if err := ctx.eval(argNode, item, func(v value.Value) error {
				items = append(items, v)
				return nil
			}); err != nil {
				return err
			}
		}
		return emit(value.ListVal(items))
	case value.KindMap:
		keys := make([]string, len(input.MapKeys))
		copy(keys, input.MapKeys)
		vals := make(map[string]value.Value, len(input.MapVals))
		for _, k := range input.MapKeys {
			if err := ctx.eval(argNode, input.MapVals[k], func(v value.Value) error {
				vals[k] = v
				return nil
			}); err != nil {
				return err
			}
		}
		return emit(value.MapVal(keys, vals))
	}
	return &EvalError{Msg: "map_values requires array or object"}
}

func (ctx *evalCtx) builtinSelect(argNode query.Node, input value.Value, emit func(value.Value) error) error {
	var pass bool
	if err := ctx.eval(argNode, input, func(v value.Value) error {
		pass = v.IsTruthy()
		return nil
	}); err != nil {
		return err
	}
	if pass {
		return emit(input)
	}
	return nil
}

func (ctx *evalCtx) builtinAdd(input value.Value, emit func(value.Value) error) error {
	if input.Kind != value.KindList {
		return &EvalError{Msg: "add requires an array"}
	}
	if len(input.List) == 0 {
		return emit(value.Null())
	}
	acc := input.List[0]
	for _, item := range input.List[1:] {
		var err error
		acc, err = addValues(acc, item)
		if err != nil {
			return err
		}
	}
	return emit(acc)
}

func (ctx *evalCtx) builtinAny(n query.Call, input value.Value, emit func(value.Value) error) error {
	if len(n.Args) == 0 {
		// any (no args) — input must be array/object of booleans
		if input.Kind == value.KindList {
			for _, item := range input.List {
				if item.IsTruthy() {
					return emit(value.BoolVal(true))
				}
			}
			return emit(value.BoolVal(false))
		}
		return &EvalError{Msg: "any requires an array"}
	}
	if len(n.Args) == 1 {
		var found bool
		err := ctx.evalIter(input, func(item value.Value) error {
			return ctx.eval(n.Args[0], item, func(v value.Value) error {
				if v.IsTruthy() {
					found = true
				}
				return nil
			})
		})
		if err != nil {
			return err
		}
		return emit(value.BoolVal(found))
	}
	// any(generator; condition)
	var found bool
	err := ctx.eval(n.Args[0], input, func(item value.Value) error {
		return ctx.eval(n.Args[1], item, func(v value.Value) error {
			if v.IsTruthy() {
				found = true
			}
			return nil
		})
	})
	if err != nil {
		return err
	}
	return emit(value.BoolVal(found))
}

func (ctx *evalCtx) builtinAll(n query.Call, input value.Value, emit func(value.Value) error) error {
	if len(n.Args) == 0 {
		if input.Kind == value.KindList {
			for _, item := range input.List {
				if !item.IsTruthy() {
					return emit(value.BoolVal(false))
				}
			}
			return emit(value.BoolVal(true))
		}
		return &EvalError{Msg: "all requires an array"}
	}
	if len(n.Args) == 1 {
		allTrue := true
		err := ctx.evalIter(input, func(item value.Value) error {
			return ctx.eval(n.Args[0], item, func(v value.Value) error {
				if !v.IsTruthy() {
					allTrue = false
				}
				return nil
			})
		})
		if err != nil {
			return err
		}
		return emit(value.BoolVal(allTrue))
	}
	allTrue := true
	err := ctx.eval(n.Args[0], input, func(item value.Value) error {
		return ctx.eval(n.Args[1], item, func(v value.Value) error {
			if !v.IsTruthy() {
				allTrue = false
			}
			return nil
		})
	})
	if err != nil {
		return err
	}
	return emit(value.BoolVal(allTrue))
}

func flattenList(items []value.Value, depth int) value.Value {
	var result []value.Value
	for _, item := range items {
		if item.Kind == value.KindList && depth != 0 {
			inner := flattenList(item.List, depth-1)
			result = append(result, inner.List...)
		} else {
			result = append(result, item)
		}
	}
	if result == nil {
		result = []value.Value{}
	}
	return value.ListVal(result)
}

func (ctx *evalCtx) builtinRange(n query.Call, input value.Value, emit func(value.Value) error) error {
	getNum := func(node query.Node) (float64, error) {
		var v value.Value
		if err := ctx.eval(node, input, func(val value.Value) error { v = val; return nil }); err != nil {
			return 0, err
		}
		if v.Kind != value.KindNumber {
			return 0, &EvalError{Msg: "range arguments must be numbers"}
		}
		return v.Number, nil
	}

	var start, end, step float64
	var err error
	switch len(n.Args) {
	case 1:
		end, err = getNum(n.Args[0])
		if err != nil {
			return err
		}
		start, step = 0, 1
	case 2:
		start, err = getNum(n.Args[0])
		if err != nil {
			return err
		}
		end, err = getNum(n.Args[1])
		if err != nil {
			return err
		}
		step = 1
	case 3:
		start, err = getNum(n.Args[0])
		if err != nil {
			return err
		}
		end, err = getNum(n.Args[1])
		if err != nil {
			return err
		}
		step, err = getNum(n.Args[2])
		if err != nil {
			return err
		}
	default:
		return &EvalError{Msg: "range requires 1, 2, or 3 arguments"}
	}

	if step == 0 {
		return &EvalError{Msg: "range step cannot be 0"}
	}
	for i := start; (step > 0 && i < end) || (step < 0 && i > end); i += step {
		if err := emit(value.NumberVal(i)); err != nil {
			return err
		}
	}
	return nil
}

func (ctx *evalCtx) builtinNth(n query.Call, input value.Value, emit func(value.Value) error) error {
	var nVal value.Value
	if err := ctx.eval(n.Args[0], input, func(v value.Value) error { nVal = v; return nil }); err != nil {
		return err
	}
	if nVal.Kind != value.KindNumber {
		return &EvalError{Msg: "nth index must be a number"}
	}
	target := int(nVal.Number)

	if len(n.Args) == 1 {
		// nth(n) with array input
		if input.Kind != value.KindList {
			return &EvalError{Msg: "nth/1 requires an array"}
		}
		if target < 0 || target >= len(input.List) {
			return &emptySignal{}
		}
		return emit(input.List[target])
	}

	// nth(n; generator)
	count := 0
	var result value.Value
	found := false
	err := ctx.eval(n.Args[1], input, func(v value.Value) error {
		if count == target {
			result = v
			found = true
			return &breakSignal{label: "__nth__"}
		}
		count++
		return nil
	})
	if err != nil {
		var bs *breakSignal
		if isBreak(err, &bs) && bs.label == "__nth__" {
			// expected
		} else if err != nil {
			return err
		}
	}
	if !found {
		return &emptySignal{}
	}
	return emit(result)
}

func (ctx *evalCtx) builtinSortBy(argNode query.Node, input value.Value, emit func(value.Value) error) error {
	if input.Kind != value.KindList {
		return &EvalError{Msg: "sort_by requires an array"}
	}
	items := make([]value.Value, len(input.List))
	copy(items, input.List)
	err := sortValues(items, func(v value.Value) (value.Value, error) {
		var key value.Value
		if err := ctx.eval(argNode, v, func(k value.Value) error { key = k; return nil }); err != nil {
			return value.Null(), err
		}
		return key, nil
	})
	if err != nil {
		return err
	}
	return emit(value.ListVal(items))
}

func (ctx *evalCtx) builtinMinMax(input value.Value, findMax bool, argNode query.Node, emit func(value.Value) error) error {
	if input.Kind != value.KindList {
		return &EvalError{Msg: "min/max requires an array"}
	}
	if len(input.List) == 0 {
		return emit(value.Null())
	}

	keyFn := func(v value.Value) (value.Value, error) { return v, nil }
	if argNode != nil {
		keyFn = func(v value.Value) (value.Value, error) {
			var key value.Value
			if err := ctx.eval(argNode, v, func(k value.Value) error { key = k; return nil }); err != nil {
				return value.Null(), err
			}
			return key, nil
		}
	}

	best := input.List[0]
	bestKey, err := keyFn(best)
	if err != nil {
		return err
	}
	for _, item := range input.List[1:] {
		k, err := keyFn(item)
		if err != nil {
			return err
		}
		cmp, err := value.Compare(k, bestKey)
		if err != nil {
			return &EvalError{Msg: err.Error()}
		}
		if (findMax && cmp > 0) || (!findMax && cmp < 0) {
			best = item
			bestKey = k
		}
	}
	return emit(best)
}

func uniqueValues(items []value.Value, keyFn func(value.Value) (value.Value, error)) value.Value {
	seen := make(map[string]bool)
	var result []value.Value
	for _, item := range items {
		k, err := keyFn(item)
		if err != nil {
			continue
		}
		var sb strings.Builder
		encodeJSON(&sb, k, false, 0)
		key := sb.String()
		if !seen[key] {
			seen[key] = true
			result = append(result, item)
		}
	}
	if result == nil {
		result = []value.Value{}
	}
	return value.ListVal(result)
}

func (ctx *evalCtx) builtinUniqueBy(argNode query.Node, input value.Value, emit func(value.Value) error) error {
	if input.Kind != value.KindList {
		return &EvalError{Msg: "unique_by requires an array"}
	}
	result := uniqueValues(input.List, func(v value.Value) (value.Value, error) {
		var key value.Value
		if err := ctx.eval(argNode, v, func(k value.Value) error { key = k; return nil }); err != nil {
			return value.Null(), err
		}
		return key, nil
	})
	return emit(result)
}

func (ctx *evalCtx) builtinGroupBy(argNode query.Node, input value.Value, emit func(value.Value) error) error {
	if input.Kind != value.KindList {
		return &EvalError{Msg: "group_by requires an array"}
	}

	type group struct {
		key     value.Value
		keyStr  string
		members []value.Value
	}

	var groups []group
	groupIdx := map[string]int{}

	for _, item := range input.List {
		var key value.Value
		if err := ctx.eval(argNode, item, func(k value.Value) error { key = k; return nil }); err != nil {
			return err
		}
		var sb strings.Builder
		encodeJSON(&sb, key, false, 0)
		ks := sb.String()
		if idx, ok := groupIdx[ks]; ok {
			groups[idx].members = append(groups[idx].members, item)
		} else {
			groupIdx[ks] = len(groups)
			groups = append(groups, group{key: key, keyStr: ks, members: []value.Value{item}})
		}
	}

	// Sort groups by key
	sort.SliceStable(groups, func(i, j int) bool {
		cmp, _ := value.Compare(groups[i].key, groups[j].key)
		return cmp < 0
	})

	result := make([]value.Value, len(groups))
	for i, g := range groups {
		result[i] = value.ListVal(g.members)
	}
	return emit(value.ListVal(result))
}

func (ctx *evalCtx) builtinToEntries(input value.Value, emit func(value.Value) error) error {
	switch input.Kind {
	case value.KindMap:
		items := make([]value.Value, len(input.MapKeys))
		for i, k := range input.MapKeys {
			entryKeys := []string{"key", "value"}
			entryVals := map[string]value.Value{
				"key":   value.StringVal(k),
				"value": input.MapVals[k],
			}
			items[i] = value.MapVal(entryKeys, entryVals)
		}
		return emit(value.ListVal(items))
	case value.KindList:
		items := make([]value.Value, len(input.List))
		for i, v := range input.List {
			entryKeys := []string{"key", "value"}
			entryVals := map[string]value.Value{
				"key":   value.NumberVal(float64(i)),
				"value": v,
			}
			items[i] = value.MapVal(entryKeys, entryVals)
		}
		return emit(value.ListVal(items))
	}
	return &EvalError{Msg: "to_entries requires object or array"}
}

func (ctx *evalCtx) builtinFromEntries(input value.Value, emit func(value.Value) error) error {
	if input.Kind != value.KindList {
		return &EvalError{Msg: "from_entries requires an array"}
	}
	var keys []string
	vals := map[string]value.Value{}
	for _, entry := range input.List {
		if entry.Kind != value.KindMap {
			return &EvalError{Msg: "from_entries: each entry must be an object"}
		}
		// Accept "key"/"name"/"Key"/"Name" as the key field
		var k string
		for _, kf := range []string{"key", "name", "Key", "Name"} {
			if kv, ok := entry.MapVals[kf]; ok {
				switch kv.Kind {
				case value.KindString:
					k = kv.Str
				case value.KindNumber:
					k = formatNumber(kv.Number)
				default:
					return &EvalError{Msg: "from_entries: key must be string or number"}
				}
				break
			}
		}
		v := entry.MapVals["value"]
		if _, exists := vals[k]; !exists {
			keys = append(keys, k)
		}
		vals[k] = v
	}
	if keys == nil {
		keys = []string{}
	}
	return emit(value.MapVal(keys, vals))
}

func (ctx *evalCtx) builtinWithEntries(argNode query.Node, input value.Value, emit func(value.Value) error) error {
	// with_entries(f) = to_entries | map(f) | from_entries
	var entries value.Value
	if err := ctx.builtinToEntries(input, func(v value.Value) error { entries = v; return nil }); err != nil {
		return err
	}
	var mapped value.Value
	if err := ctx.builtinMap(argNode, entries, func(v value.Value) error { mapped = v; return nil }); err != nil {
		return err
	}
	return ctx.builtinFromEntries(mapped, emit)
}

func (ctx *evalCtx) builtinGetpath(pathNode query.Node, input value.Value, emit func(value.Value) error) error {
	return ctx.eval(pathNode, input, func(pathArr value.Value) error {
		if pathArr.Kind != value.KindList {
			return &EvalError{Msg: "getpath requires an array path"}
		}
		cur := input
		for _, step := range pathArr.List {
			switch step.Kind {
			case value.KindString:
				if cur.Kind != value.KindMap {
					cur = value.Null()
					break
				}
				cur = cur.MapVals[step.Str]
			case value.KindNumber:
				if cur.Kind != value.KindList {
					cur = value.Null()
					break
				}
				idx := int(step.Number)
				if idx < 0 || idx >= len(cur.List) {
					cur = value.Null()
					break
				}
				cur = cur.List[idx]
			default:
				return &EvalError{Msg: "path element must be string or number"}
			}
		}
		return emit(cur)
	})
}

func (ctx *evalCtx) builtinSetpath(pathNode, valNode query.Node, input value.Value, emit func(value.Value) error) error {
	return ctx.eval(pathNode, input, func(pathArr value.Value) error {
		return ctx.eval(valNode, input, func(newVal value.Value) error {
			result := setAtPath(input, pathArr.List, newVal)
			return emit(result)
		})
	})
}

func setAtPath(root value.Value, path []value.Value, newVal value.Value) value.Value {
	if len(path) == 0 {
		return newVal
	}
	step := path[0]
	rest := path[1:]

	switch step.Kind {
	case value.KindString:
		if root.Kind == value.KindNull {
			root = value.EmptyMap()
		}
		if root.Kind != value.KindMap {
			root = value.EmptyMap()
		}
		cur := root.MapVals[step.Str]
		return mapSet(root, step.Str, setAtPath(cur, rest, newVal))
	case value.KindNumber:
		idx := int(step.Number)
		if root.Kind == value.KindNull {
			root = value.ListVal([]value.Value{})
		}
		if root.Kind != value.KindList {
			return root
		}
		items := make([]value.Value, len(root.List))
		copy(items, root.List)
		for len(items) <= idx {
			items = append(items, value.Null())
		}
		items[idx] = setAtPath(items[idx], rest, newVal)
		return value.ListVal(items)
	}
	return root
}

func (ctx *evalCtx) builtinDelpaths(pathsNode query.Node, input value.Value, emit func(value.Value) error) error {
	return ctx.eval(pathsNode, input, func(paths value.Value) error {
		if paths.Kind != value.KindList {
			return &EvalError{Msg: "delpaths requires an array of paths"}
		}
		result := input
		for _, p := range paths.List {
			if p.Kind != value.KindList {
				return &EvalError{Msg: "each path must be an array"}
			}
			result = deleteAtPath(result, p.List)
		}
		return emit(result)
	})
}

func deleteAtPath(root value.Value, path []value.Value) value.Value {
	if len(path) == 0 {
		return value.Null()
	}
	step := path[0]
	rest := path[1:]
	if len(rest) == 0 {
		switch step.Kind {
		case value.KindString:
			if root.Kind != value.KindMap {
				return root
			}
			return mapDelete(root, step.Str)
		case value.KindNumber:
			if root.Kind != value.KindList {
				return root
			}
			idx := int(step.Number)
			if idx < 0 || idx >= len(root.List) {
				return root
			}
			items := make([]value.Value, 0, len(root.List)-1)
			items = append(items, root.List[:idx]...)
			items = append(items, root.List[idx+1:]...)
			return value.ListVal(items)
		}
		return root
	}
	switch step.Kind {
	case value.KindString:
		if root.Kind != value.KindMap {
			return root
		}
		cur := root.MapVals[step.Str]
		return mapSet(root, step.Str, deleteAtPath(cur, rest))
	case value.KindNumber:
		if root.Kind != value.KindList {
			return root
		}
		idx := int(step.Number)
		if idx < 0 || idx >= len(root.List) {
			return root
		}
		items := make([]value.Value, len(root.List))
		copy(items, root.List)
		items[idx] = deleteAtPath(items[idx], rest)
		return value.ListVal(items)
	}
	return root
}

func (ctx *evalCtx) builtinPaths(n query.Call, input value.Value, emit func(value.Value) error) error {
	var filter query.Node
	if len(n.Args) == 1 {
		filter = n.Args[0]
	}
	return collectPaths(input, []value.Value{}, filter, ctx, emit)
}

func collectPaths(v value.Value, path []value.Value, filter query.Node, ctx *evalCtx, emit func(value.Value) error) error {
	switch v.Kind {
	case value.KindList:
		for i, item := range v.List {
			newPath := append(append([]value.Value{}, path...), value.NumberVal(float64(i)))
			if filter != nil {
				var pass bool
				if err := ctx.eval(filter, item, func(r value.Value) error { pass = r.IsTruthy(); return nil }); err == nil && pass {
					if err := emit(value.ListVal(newPath)); err != nil {
						return err
					}
				}
			} else {
				if err := emit(value.ListVal(newPath)); err != nil {
					return err
				}
			}
			if err := collectPaths(item, newPath, filter, ctx, emit); err != nil {
				return err
			}
		}
	case value.KindMap:
		for _, k := range v.MapKeys {
			newPath := append(append([]value.Value{}, path...), value.StringVal(k))
			item := v.MapVals[k]
			if filter != nil {
				var pass bool
				if err := ctx.eval(filter, item, func(r value.Value) error { pass = r.IsTruthy(); return nil }); err == nil && pass {
					if err := emit(value.ListVal(newPath)); err != nil {
						return err
					}
				}
			} else {
				if err := emit(value.ListVal(newPath)); err != nil {
					return err
				}
			}
			if err := collectPaths(item, newPath, filter, ctx, emit); err != nil {
				return err
			}
		}
	}
	return nil
}

func (ctx *evalCtx) builtinLeafPaths(input value.Value, emit func(value.Value) error) error {
	return collectLeafPaths(input, []value.Value{}, emit)
}

func collectLeafPaths(v value.Value, path []value.Value, emit func(value.Value) error) error {
	switch v.Kind {
	case value.KindList:
		if len(v.List) == 0 {
			return emit(value.ListVal(path))
		}
		for i, item := range v.List {
			newPath := append(append([]value.Value{}, path...), value.NumberVal(float64(i)))
			if err := collectLeafPaths(item, newPath, emit); err != nil {
				return err
			}
		}
	case value.KindMap:
		if len(v.MapKeys) == 0 {
			return emit(value.ListVal(path))
		}
		for _, k := range v.MapKeys {
			newPath := append(append([]value.Value{}, path...), value.StringVal(k))
			if err := collectLeafPaths(v.MapVals[k], newPath, emit); err != nil {
				return err
			}
		}
	default:
		return emit(value.ListVal(path))
	}
	return nil
}

func (ctx *evalCtx) builtinPath(argNode query.Node, input value.Value, emit func(value.Value) error) error {
	// Collect the path expression that leads to each output
	return collectPathExpr(argNode, input, []value.Value{}, ctx, emit)
}

func collectPathExpr(node query.Node, input value.Value, currentPath []value.Value, ctx *evalCtx, emit func(value.Value) error) error {
	switch n := node.(type) {
	case query.Identity:
		return emit(value.ListVal(currentPath))
	case query.Field:
		return emit(value.ListVal(append(append([]value.Value{}, currentPath...), value.StringVal(n.Name))))
	case query.Pipe:
		return collectPathExpr(n.Left, input, currentPath, ctx, func(leftPath value.Value) error {
			var leftVal value.Value
			if err := ctx.eval(n.Left, input, func(v value.Value) error { leftVal = v; return nil }); err != nil {
				return err
			}
			return collectPathExpr(n.Right, leftVal, leftPath.List, ctx, emit)
		})
	case query.Iter:
		switch input.Kind {
		case value.KindList:
			for i := range input.List {
				p := append(append([]value.Value{}, currentPath...), value.NumberVal(float64(i)))
				if err := emit(value.ListVal(p)); err != nil {
					return err
				}
			}
		case value.KindMap:
			for _, k := range input.MapKeys {
				p := append(append([]value.Value{}, currentPath...), value.StringVal(k))
				if err := emit(value.ListVal(p)); err != nil {
					return err
				}
			}
		}
		return nil
	default:
		// Fall back: just eval and return current path for each output
		return ctx.eval(node, input, func(_ value.Value) error {
			return emit(value.ListVal(currentPath))
		})
	}
}

func (ctx *evalCtx) builtinIndices(name string, argNode query.Node, input value.Value, emit func(value.Value) error) error {
	return ctx.eval(argNode, input, func(needle value.Value) error {
		var indices []value.Value
		switch input.Kind {
		case value.KindString:
			if needle.Kind != value.KindString {
				return &EvalError{Msg: "string indices requires string needle"}
			}
			s := input.Str
			n := needle.Str
			for i := 0; i < len(s); {
				idx := strings.Index(s[i:], n)
				if idx < 0 {
					break
				}
				abs := i + idx
				indices = append(indices, value.NumberVal(float64(abs)))
				i = abs + len(n)
				if len(n) == 0 {
					i++
				}
			}
		case value.KindList:
			for i := range input.List {
				if needle.Kind == value.KindList {
					if i+len(needle.List) > len(input.List) {
						break
					}
					match := true
					for j, ni := range needle.List {
						if !value.Equal(input.List[i+j], ni) {
							match = false
							break
						}
					}
					if match {
						indices = append(indices, value.NumberVal(float64(i)))
					}
				} else {
					if value.Equal(input.List[i], needle) {
						indices = append(indices, value.NumberVal(float64(i)))
					}
				}
			}
		default:
			return &EvalError{Msg: "indices requires string or array"}
		}

		if indices == nil {
			indices = []value.Value{}
		}
		switch name {
		case "indices":
			return emit(value.ListVal(indices))
		case "index":
			if len(indices) == 0 {
				return emit(value.Null())
			}
			return emit(indices[0])
		case "rindex":
			if len(indices) == 0 {
				return emit(value.Null())
			}
			return emit(indices[len(indices)-1])
		}
		return nil
	})
}

func (ctx *evalCtx) builtinLimit(nNode, genNode query.Node, input value.Value, emit func(value.Value) error) error {
	var n int
	if err := ctx.eval(nNode, input, func(v value.Value) error {
		if v.Kind != value.KindNumber {
			return &EvalError{Msg: "limit: n must be a number"}
		}
		n = int(v.Number)
		return nil
	}); err != nil {
		return err
	}

	count := 0
	err := ctx.eval(genNode, input, func(v value.Value) error {
		if count >= n {
			return &breakSignal{label: "__limit__"}
		}
		count++
		return emit(v)
	})
	if err != nil {
		var bs *breakSignal
		if isBreak(err, &bs) && bs.label == "__limit__" {
			return nil
		}
		return err
	}
	return nil
}

func (ctx *evalCtx) builtinUntil(condNode, updateNode query.Node, input value.Value, emit func(value.Value) error) error {
	cur := input
	for {
		var cond bool
		if err := ctx.eval(condNode, cur, func(v value.Value) error { cond = v.IsTruthy(); return nil }); err != nil {
			return err
		}
		if cond {
			return emit(cur)
		}
		if err := ctx.eval(updateNode, cur, func(v value.Value) error { cur = v; return nil }); err != nil {
			return err
		}
	}
}

func (ctx *evalCtx) builtinWhile(condNode, updateNode query.Node, input value.Value, emit func(value.Value) error) error {
	cur := input
	for {
		var cond bool
		if err := ctx.eval(condNode, cur, func(v value.Value) error { cond = v.IsTruthy(); return nil }); err != nil {
			return err
		}
		if !cond {
			break
		}
		if err := emit(cur); err != nil {
			return err
		}
		if err := ctx.eval(updateNode, cur, func(v value.Value) error { cur = v; return nil }); err != nil {
			return err
		}
	}
	return nil
}

func (ctx *evalCtx) builtinRepeat(updateNode query.Node, input value.Value, emit func(value.Value) error) error {
	cur := input
	for {
		if err := ctx.eval(updateNode, cur, func(v value.Value) error { cur = v; return nil }); err != nil {
			return err
		}
		if err := emit(cur); err != nil {
			return err
		}
	}
}

func (ctx *evalCtx) builtinRecurse(n query.Call, input value.Value, emit func(value.Value) error) error {
	if len(n.Args) == 0 {
		return ctx.evalRecursive(input, emit, 0)
	}
	// recurse(f) or recurse(f; cond)
	var cond query.Node
	if len(n.Args) >= 2 {
		cond = n.Args[1]
	}
	return ctx.recurseFn(n.Args[0], cond, input, emit, 0)
}

func (ctx *evalCtx) recurseFn(fn query.Node, cond query.Node, input value.Value, emit func(value.Value) error, depth int) error {
	if depth > maxRecursionDepth {
		return &EvalError{Msg: "recursion depth exceeded in recurse"}
	}
	if err := emit(input); err != nil {
		return err
	}
	return ctx.eval(fn, input, func(child value.Value) error {
		if cond != nil {
			var pass bool
			if err := ctx.eval(cond, child, func(v value.Value) error { pass = v.IsTruthy(); return nil }); err != nil {
				return err
			}
			if !pass {
				return nil
			}
		}
		return ctx.recurseFn(fn, cond, child, emit, depth+1)
	})
}

func (ctx *evalCtx) builtinWalk(fn query.Node, input value.Value, emit func(value.Value) error) error {
	walked, err := ctx.walkValue(fn, input)
	if err != nil {
		return err
	}
	return emit(walked)
}

func (ctx *evalCtx) walkValue(fn query.Node, v value.Value) (value.Value, error) {
	var transformed value.Value
	switch v.Kind {
	case value.KindList:
		items := make([]value.Value, len(v.List))
		for i, item := range v.List {
			w, err := ctx.walkValue(fn, item)
			if err != nil {
				return value.Null(), err
			}
			items[i] = w
		}
		v = value.ListVal(items)
	case value.KindMap:
		keys := make([]string, len(v.MapKeys))
		copy(keys, v.MapKeys)
		vals := make(map[string]value.Value, len(v.MapVals))
		for _, k := range v.MapKeys {
			w, err := ctx.walkValue(fn, v.MapVals[k])
			if err != nil {
				return value.Null(), err
			}
			vals[k] = w
		}
		v = value.MapVal(keys, vals)
	}
	if err := ctx.eval(fn, v, func(res value.Value) error {
		transformed = res
		return nil
	}); err != nil {
		return value.Null(), err
	}
	return transformed, nil
}

func (ctx *evalCtx) builtinInfiniteRange(input value.Value, emit func(value.Value) error) error {
	for i := float64(0); ; i++ {
		if err := emit(value.NumberVal(i)); err != nil {
			return err
		}
	}
}

func (ctx *evalCtx) builtinTest(args []query.Node, input value.Value, emit func(value.Value) error) error {
	if input.Kind != value.KindString {
		return &EvalError{Msg: "test requires a string input"}
	}
	return ctx.eval(args[0], input, func(pattern value.Value) error {
		if pattern.Kind != value.KindString {
			return &EvalError{Msg: "test pattern must be a string"}
		}
		matched := strings.Contains(input.Str, pattern.Str)
		return emit(value.BoolVal(matched))
	})
}

func (ctx *evalCtx) builtinSub(global bool, args []query.Node, input value.Value, emit func(value.Value) error) error {
	if input.Kind != value.KindString {
		return &EvalError{Msg: "sub/gsub requires a string input"}
	}
	return ctx.eval(args[0], input, func(pattern value.Value) error {
		if pattern.Kind != value.KindString {
			return &EvalError{Msg: "sub pattern must be a string"}
		}
		return ctx.eval(args[1], input, func(repl value.Value) error {
			if repl.Kind != value.KindString {
				return &EvalError{Msg: "sub replacement must be a string"}
			}
			if global {
				return emit(value.StringVal(strings.ReplaceAll(input.Str, pattern.Str, repl.Str)))
			}
			return emit(value.StringVal(strings.Replace(input.Str, pattern.Str, repl.Str, 1)))
		})
	})
}

func (ctx *evalCtx) builtinScan(argNode query.Node, input value.Value, emit func(value.Value) error) error {
	if input.Kind != value.KindString {
		return &EvalError{Msg: "scan requires a string"}
	}
	return ctx.eval(argNode, input, func(pattern value.Value) error {
		if pattern.Kind != value.KindString {
			return &EvalError{Msg: "scan pattern must be a string"}
		}
		// Simple substring scan
		s := input.Str
		p := pattern.Str
		for {
			idx := strings.Index(s, p)
			if idx < 0 {
				break
			}
			if err := emit(value.StringVal(p)); err != nil {
				return err
			}
			s = s[idx+len(p):]
		}
		return nil
	})
}

func (ctx *evalCtx) builtinSplits(argNode query.Node, input value.Value, emit func(value.Value) error) error {
	if input.Kind != value.KindString {
		return &EvalError{Msg: "splits requires a string"}
	}
	return ctx.eval(argNode, input, func(sep value.Value) error {
		if sep.Kind != value.KindString {
			return &EvalError{Msg: "splits separator must be a string"}
		}
		parts := strings.Split(input.Str, sep.Str)
		for _, p := range parts {
			if err := emit(value.StringVal(p)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (ctx *evalCtx) builtinTojson(input value.Value, emit func(value.Value) error) error {
	var sb strings.Builder
	encodeJSON(&sb, input, false, 0)
	return emit(value.StringVal(sb.String()))
}

func (ctx *evalCtx) builtinFromjson(input value.Value, emit func(value.Value) error) error {
	if input.Kind != value.KindString {
		return &EvalError{Msg: "fromjson requires a string"}
	}
	v, err := parseJSONValue(input.Str)
	if err != nil {
		return &EvalError{Msg: fmt.Sprintf("fromjson: %v", err)}
	}
	return emit(v)
}

func (ctx *evalCtx) builtinBuiltins(emit func(value.Value) error) error {
	names := []string{
		"type/0", "length/0", "keys/0", "values/0", "has/1", "in/1",
		"contains/1", "inside/1", "tostring/0", "tonumber/0",
		"ascii_downcase/0", "ascii_upcase/0", "ltrimstr/1", "rtrimstr/1",
		"startswith/1", "endswith/1", "split/1", "join/1", "test/1",
		"explode/0", "implode/0", "tojson/0", "fromjson/0",
		"map/1", "map_values/1", "select/1", "empty/0", "error/0", "error/1",
		"add/0", "any/0", "any/1", "any/2", "all/0", "all/1", "all/2",
		"flatten/0", "flatten/1", "range/1", "range/2", "range/3",
		"first/0", "first/1", "last/0", "last/1", "nth/1", "nth/2",
		"reverse/0", "unique/0", "unique_by/1", "group_by/1",
		"sort/0", "sort_by/1", "min/0", "max/0", "min_by/1", "max_by/1",
		"to_entries/0", "from_entries/0", "with_entries/1",
		"del/1", "getpath/1", "setpath/2", "delpaths/1", "paths/0", "paths/1",
		"leaf_paths/0", "path/1",
		"floor/0", "ceil/0", "round/0", "fabs/0", "sqrt/0", "pow/1",
		"not/0", "null/0", "true/0", "false/0",
		"recurse/0", "recurse/1", "recurse/2", "walk/1",
		"limit/2", "until/2", "while/2", "repeat/1",
		"indices/1", "index/1", "rindex/1",
		"utf8bytelength/0", "keys_unsorted/0",
		"isvalid/1", "debug/0",
		"gsub/2", "sub/2", "scan/1", "splits/1",
		"builtins/0",
	}
	items := make([]value.Value, len(names))
	for i, n := range names {
		items[i] = value.StringVal(n)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Str < items[j].Str })
	return emit(value.ListVal(items))
}

// --- Helper utilities -------------------------------------------------------

func formatNumber(f float64) string {
	if f == math.Trunc(f) && !math.IsInf(f, 0) && !math.IsNaN(f) && math.Abs(f) < 1e15 {
		return strconv.FormatInt(int64(f), 10)
	}
	return strconv.FormatFloat(f, 'g', -1, 64)
}

func isBreak(err error, target **breakSignal) bool {
	if err == nil {
		return false
	}
	if bs, ok := err.(*breakSignal); ok {
		if target != nil {
			*target = bs
		}
		return true
	}
	return false
}

// encodeJSON is declared here as a forward reference; the real impl is in encode package.
// We use a local inline version to avoid import cycles.
func encodeJSON(sb *strings.Builder, v value.Value, pretty bool, indent int) {
	switch v.Kind {
	case value.KindNull:
		sb.WriteString("null")
	case value.KindBool:
		if v.Bool {
			sb.WriteString("true")
		} else {
			sb.WriteString("false")
		}
	case value.KindNumber:
		sb.WriteString(formatNumber(v.Number))
	case value.KindString:
		sb.WriteByte('"')
		for _, r := range v.Str {
			switch r {
			case '"':
				sb.WriteString(`\"`)
			case '\\':
				sb.WriteString(`\\`)
			case '\n':
				sb.WriteString(`\n`)
			case '\r':
				sb.WriteString(`\r`)
			case '\t':
				sb.WriteString(`\t`)
			default:
				if r < 0x20 {
					fmt.Fprintf(sb, `\u%04x`, r)
				} else {
					sb.WriteRune(r)
				}
			}
		}
		sb.WriteByte('"')
	case value.KindList:
		sb.WriteByte('[')
		for i, item := range v.List {
			if i > 0 {
				sb.WriteByte(',')
			}
			encodeJSON(sb, item, false, 0)
		}
		sb.WriteByte(']')
	case value.KindMap:
		sb.WriteByte('{')
		for i, k := range v.MapKeys {
			if i > 0 {
				sb.WriteByte(',')
			}
			encodeJSON(sb, value.StringVal(k), false, 0)
			sb.WriteByte(':')
			encodeJSON(sb, v.MapVals[k], false, 0)
		}
		sb.WriteByte('}')
	}
}

// parseJSONValue is a minimal JSON parser used by fromjson.
func parseJSONValue(s string) (value.Value, error) {
	s = strings.TrimSpace(s)
	if s == "null" {
		return value.Null(), nil
	}
	if s == "true" {
		return value.BoolVal(true), nil
	}
	if s == "false" {
		return value.BoolVal(false), nil
	}
	if len(s) > 0 && s[0] == '"' {
		// Parse string
		if len(s) < 2 || s[len(s)-1] != '"' {
			return value.Null(), fmt.Errorf("invalid JSON string")
		}
		return value.StringVal(s[1 : len(s)-1]), nil
	}
	if len(s) > 0 && (s[0] == '-' || (s[0] >= '0' && s[0] <= '9')) {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return value.Null(), err
		}
		return value.NumberVal(f), nil
	}
	// For complex JSON, use encoding/json
	return parseComplexJSON(s)
}

func parseComplexJSON(s string) (value.Value, error) {
	// Use encoding/json for complex types
	var raw interface{}
	if err := jsonUnmarshal([]byte(s), &raw); err != nil {
		return value.Null(), err
	}
	return fromInterface(raw)
}

func fromInterface(v interface{}) (value.Value, error) {
	if v == nil {
		return value.Null(), nil
	}
	switch t := v.(type) {
	case bool:
		return value.BoolVal(t), nil
	case float64:
		return value.NumberVal(t), nil
	case string:
		return value.StringVal(t), nil
	case []interface{}:
		items := make([]value.Value, len(t))
		for i, item := range t {
			v, err := fromInterface(item)
			if err != nil {
				return value.Null(), err
			}
			items[i] = v
		}
		return value.ListVal(items), nil
	case map[string]interface{}:
		var keys []string
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		vals := make(map[string]value.Value, len(t))
		for _, k := range keys {
			v, err := fromInterface(t[k])
			if err != nil {
				return value.Null(), err
			}
			vals[k] = v
		}
		return value.MapVal(keys, vals), nil
	}
	return value.Null(), fmt.Errorf("unsupported JSON type %T", v)
}

func (ctx *evalCtx) builtinMathF(input value.Value, emit func(value.Value) error, fn func(float64) float64) error {
	if input.Kind != value.KindNumber {
		return &EvalError{Msg: fmt.Sprintf("math function requires a number, got %s", input.TypeName())}
	}
	return emit(value.NumberVal(fn(input.Number)))
}

func (ctx *evalCtx) builtinMath2(argNode query.Node, input value.Value, emit func(value.Value) error, fn func(float64, float64) float64) error {
	if input.Kind != value.KindNumber {
		return &EvalError{Msg: fmt.Sprintf("math function requires a number input, got %s", input.TypeName())}
	}
	return ctx.eval(argNode, input, func(arg value.Value) error {
		if arg.Kind != value.KindNumber {
			return &EvalError{Msg: fmt.Sprintf("math function requires a number argument, got %s", arg.TypeName())}
		}
		return emit(value.NumberVal(fn(input.Number, arg.Number)))
	})
}
