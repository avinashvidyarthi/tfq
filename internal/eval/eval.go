// Package eval executes a parsed query AST over tfq Values.
// It follows jq's stream-based model: each node may emit zero, one, or many
// outputs. Results are delivered via a callback to avoid allocating large slices.
package eval

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/avinashvidyarthi/tfq/internal/query"
	"github.com/avinashvidyarthi/tfq/internal/value"
)

// EvalError is a runtime evaluation error (exit code 3).
type EvalError struct{ Msg string }

func (e *EvalError) Error() string { return e.Msg }

// evalErr is a sentinel used internally for jq's error() builtin.
type evalErr struct{ msg string }

func (e *evalErr) Error() string { return e.msg }

// breakSignal is used for label/break flow control.
type breakSignal struct{ label string }

func (b *breakSignal) Error() string { return "break $" + b.label }

// emptySignal is used by the empty builtin.
type emptySignal struct{}

func (emptySignal) Error() string { return "empty" }

const maxRecursionDepth = 128

// Env holds variables bound via --arg / --argjson and $__loc__ etc.
type Env map[string]value.Value

// Eval evaluates the AST node against input, calling emit for each output.
// Extra variables (from --arg/--argjson) can be passed in vars.
func Eval(node query.Node, input value.Value, vars Env, emit func(value.Value) error) error {
	ctx := &evalCtx{vars: vars, depth: 0}
	return ctx.eval(node, input, emit)
}

type evalCtx struct {
	vars  Env
	depth int
}

func (ctx *evalCtx) eval(node query.Node, input value.Value, emit func(value.Value) error) error {
	switch n := node.(type) {

	// --- Literals ---
	case query.Identity:
		return emit(input)

	case query.Literal:
		return emit(literalToValue(n.Val))

	case query.Var:
		v, ok := ctx.vars[n.Name]
		if !ok {
			return &EvalError{Msg: fmt.Sprintf("variable $%s is not defined", n.Name)}
		}
		return emit(v)

	// --- Field / index access ---
	case query.Field:
		if input.Kind == value.KindNull {
			return emit(value.Null())
		}
		if input.Kind != value.KindMap {
			return &EvalError{Msg: fmt.Sprintf("null (null) and string (%q) cannot be iterated over", n.Name)}
		}
		v, ok := input.MapVals[n.Name]
		if !ok {
			return emit(value.Null())
		}
		return emit(v)

	case query.Index:
		return ctx.evalIndex(n, input, emit)

	case query.Slice:
		return ctx.evalSlice(n, input, emit)

	case query.Iter:
		return ctx.evalIter(input, emit)

	case query.RecursiveDescent:
		return ctx.evalRecursive(input, emit, 0)

	// --- Composition ---
	case query.Pipe:
		return ctx.eval(n.Left, input, func(v value.Value) error {
			return ctx.eval(n.Right, v, emit)
		})

	case query.Comma:
		if err := ctx.eval(n.Left, input, emit); err != nil {
			return err
		}
		return ctx.eval(n.Right, input, emit)

	case query.Alternative:
		var got []value.Value
		err := ctx.eval(n.Left, input, func(v value.Value) error {
			got = append(got, v)
			return nil
		})
		if err != nil {
			// Left produced an error — try right
			return ctx.eval(n.Right, input, emit)
		}
		// Emit all truthy; if all falsy, emit from right
		anyTruthy := false
		for _, v := range got {
			if v.IsTruthy() {
				anyTruthy = true
				if err := emit(v); err != nil {
					return err
				}
			}
		}
		if !anyTruthy {
			return ctx.eval(n.Right, input, emit)
		}
		return nil

	// --- Constructors ---
	case query.ArrayCons:
		return ctx.evalArrayCons(n, input, emit)

	case query.ObjectCons:
		return ctx.evalObjectCons(n, input, emit)

	// --- Boolean / comparison ---
	case query.BinOp:
		return ctx.evalBinOp(n, input, emit)

	case query.UnaryOp:
		return ctx.evalUnaryOp(n, input, emit)

	// --- Control flow ---
	case query.IfExpr:
		return ctx.evalIf(n, input, emit)

	case query.TryCatch:
		return ctx.evalTryCatch(n, input, emit)

	case query.Reduce:
		return ctx.evalReduce(n, input, emit)

	case query.Foreach:
		return ctx.evalForeach(n, input, emit)

	case query.Label:
		return ctx.evalLabel(n, input, emit)

	case query.Break:
		return &breakSignal{label: n.Name}

	// --- Update / del ---
	case query.Update:
		return ctx.evalUpdate(n, input, emit)

	case query.Del:
		return ctx.evalDel(n, input, emit)

	// --- Builtins ---
	case query.Call:
		return ctx.evalCall(n, input, emit)

	default:
		return &EvalError{Msg: fmt.Sprintf("unsupported AST node type %T", node)}
	}
}

// --- Index / Slice / Iter ---------------------------------------------------

func (ctx *evalCtx) evalIndex(n query.Index, input value.Value, emit func(value.Value) error) error {
	var idxVal value.Value
	if err := ctx.eval(n.Expr, input, func(v value.Value) error {
		idxVal = v
		return nil
	}); err != nil {
		return err
	}

	switch input.Kind {
	case value.KindNull:
		return emit(value.Null())

	case value.KindList:
		if idxVal.Kind != value.KindNumber {
			return &EvalError{Msg: fmt.Sprintf("cannot index array with %s", idxVal.TypeName())}
		}
		idx := int(idxVal.Number)
		l := len(input.List)
		if idx < 0 {
			idx = l + idx
		}
		if idx < 0 || idx >= l {
			return emit(value.Null())
		}
		return emit(input.List[idx])

	case value.KindMap:
		if idxVal.Kind != value.KindString {
			return &EvalError{Msg: fmt.Sprintf("cannot index object with %s", idxVal.TypeName())}
		}
		v, ok := input.MapVals[idxVal.Str]
		if !ok {
			return emit(value.Null())
		}
		return emit(v)

	case value.KindString:
		if idxVal.Kind != value.KindNumber {
			return &EvalError{Msg: fmt.Sprintf("cannot index string with %s", idxVal.TypeName())}
		}
		runes := []rune(input.Str)
		idx := int(idxVal.Number)
		if idx < 0 {
			idx = len(runes) + idx
		}
		if idx < 0 || idx >= len(runes) {
			return emit(value.Null())
		}
		return emit(value.NumberVal(float64(runes[idx])))

	default:
		return &EvalError{Msg: fmt.Sprintf("cannot index %s", input.TypeName())}
	}
}

func (ctx *evalCtx) evalSlice(n query.Slice, input value.Value, emit func(value.Value) error) error {
	getIdx := func(node query.Node, def int) (int, error) {
		if node == nil {
			return def, nil
		}
		var v value.Value
		if err := ctx.eval(node, input, func(val value.Value) error { v = val; return nil }); err != nil {
			return 0, err
		}
		if v.Kind != value.KindNumber {
			return 0, &EvalError{Msg: "slice index must be a number"}
		}
		return int(v.Number), nil
	}

	switch input.Kind {
	case value.KindList:
		l := len(input.List)
		from, err := getIdx(n.From, 0)
		if err != nil {
			return err
		}
		to, err := getIdx(n.To, l)
		if err != nil {
			return err
		}
		from = clampIdx(from, l)
		to = clampIdx(to, l)
		if from > to {
			from = to
		}
		return emit(value.ListVal(input.List[from:to]))

	case value.KindString:
		runes := []rune(input.Str)
		l := len(runes)
		from, err := getIdx(n.From, 0)
		if err != nil {
			return err
		}
		to, err := getIdx(n.To, l)
		if err != nil {
			return err
		}
		from = clampIdx(from, l)
		to = clampIdx(to, l)
		if from > to {
			from = to
		}
		return emit(value.StringVal(string(runes[from:to])))

	default:
		return &EvalError{Msg: fmt.Sprintf("cannot slice %s", input.TypeName())}
	}
}

func clampIdx(idx, length int) int {
	if idx < 0 {
		idx = length + idx
	}
	if idx < 0 {
		idx = 0
	}
	if idx > length {
		idx = length
	}
	return idx
}

func (ctx *evalCtx) evalIter(input value.Value, emit func(value.Value) error) error {
	switch input.Kind {
	case value.KindList:
		for _, item := range input.List {
			if err := emit(item); err != nil {
				return err
			}
		}
		return nil
	case value.KindMap:
		for _, k := range input.MapKeys {
			if err := emit(input.MapVals[k]); err != nil {
				return err
			}
		}
		return nil
	case value.KindNull:
		return &EvalError{Msg: "null (null) is not iterable"}
	default:
		return &EvalError{Msg: fmt.Sprintf("%s is not iterable", input.TypeName())}
	}
}

func (ctx *evalCtx) evalRecursive(input value.Value, emit func(value.Value) error, depth int) error {
	if depth > maxRecursionDepth {
		return &EvalError{Msg: "recursion depth exceeded in recursive descent (..)"}
	}
	if err := emit(input); err != nil {
		return err
	}
	switch input.Kind {
	case value.KindList:
		for _, item := range input.List {
			if err := ctx.evalRecursive(item, emit, depth+1); err != nil {
				return err
			}
		}
	case value.KindMap:
		for _, k := range input.MapKeys {
			if err := ctx.evalRecursive(input.MapVals[k], emit, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

// --- Constructors -----------------------------------------------------------

func (ctx *evalCtx) evalArrayCons(n query.ArrayCons, input value.Value, emit func(value.Value) error) error {
	if n.Expr == nil {
		return emit(value.ListVal(nil))
	}
	var items []value.Value
	if err := ctx.eval(n.Expr, input, func(v value.Value) error {
		items = append(items, v)
		return nil
	}); err != nil {
		if errors.As(err, &emptySignal{}) {
			return emit(value.ListVal(nil))
		}
		return err
	}
	if items == nil {
		items = []value.Value{}
	}
	return emit(value.ListVal(items))
}

func (ctx *evalCtx) evalObjectCons(n query.ObjectCons, input value.Value, emit func(value.Value) error) error {
	// Object construction can fan-out if any field expression emits multiple values.
	return ctx.buildObjectField(n.Fields, 0, []string{}, map[string]value.Value{}, input, emit)
}

// buildObjectField is the object constructor with proper fan-out.
func (ctx *evalCtx) buildObjectField(
	fields []query.ObjField,
	idx int,
	keys []string,
	vals map[string]value.Value,
	input value.Value,
	emit func(value.Value) error,
) error {
	if idx == len(fields) {
		kk := make([]string, len(keys))
		copy(kk, keys)
		vv := make(map[string]value.Value, len(vals))
		for k, v := range vals {
			vv[k] = v
		}
		return emit(value.MapVal(kk, vv))
	}

	f := fields[idx]

	type pair struct{ k string; v value.Value }
	var pairs []pair

	getKey := func(keyFn func(string) error) error {
		if f.IsComputed {
			return ctx.eval(f.KeyExpr, input, func(kv value.Value) error {
				if kv.Kind != value.KindString {
					return &EvalError{Msg: fmt.Sprintf("object key must be string, got %s", kv.TypeName())}
				}
				return keyFn(kv.Str)
			})
		}
		return keyFn(f.Key)
	}

	var collectErr error
	collectErr = getKey(func(k string) error {
		return ctx.eval(f.Val, input, func(v value.Value) error {
			pairs = append(pairs, pair{k, v})
			return nil
		})
	})
	if collectErr != nil {
		return collectErr
	}

	for _, p := range pairs {
		newKeys := append(append([]string{}, keys...), p.k)
		newVals := make(map[string]value.Value, len(vals)+1)
		for k, v := range vals {
			newVals[k] = v
		}
		newVals[p.k] = p.v
		if err := ctx.buildObjectField(fields, idx+1, newKeys, newVals, input, emit); err != nil {
			return err
		}
	}
	return nil
}

// --- BinOp / UnaryOp --------------------------------------------------------

func (ctx *evalCtx) evalBinOp(n query.BinOp, input value.Value, emit func(value.Value) error) error {
	var lefts, rights []value.Value

	if err := ctx.eval(n.Left, input, func(v value.Value) error {
		lefts = append(lefts, v)
		return nil
	}); err != nil {
		return err
	}
	if err := ctx.eval(n.Right, input, func(v value.Value) error {
		rights = append(rights, v)
		return nil
	}); err != nil {
		return err
	}

	for _, l := range lefts {
		for _, r := range rights {
			result, err := applyBinOp(n.Op, l, r)
			if err != nil {
				return err
			}
			if err := emit(result); err != nil {
				return err
			}
		}
	}
	return nil
}

func applyBinOp(op string, l, r value.Value) (value.Value, error) {
	switch op {
	case "==":
		return value.BoolVal(value.Equal(l, r)), nil
	case "!=":
		return value.BoolVal(!value.Equal(l, r)), nil
	case "and":
		return value.BoolVal(l.IsTruthy() && r.IsTruthy()), nil
	case "or":
		return value.BoolVal(l.IsTruthy() || r.IsTruthy()), nil
	case "<", "<=", ">", ">=":
		cmp, err := value.Compare(l, r)
		if err != nil {
			return value.Null(), &EvalError{Msg: err.Error()}
		}
		switch op {
		case "<":
			return value.BoolVal(cmp < 0), nil
		case "<=":
			return value.BoolVal(cmp <= 0), nil
		case ">":
			return value.BoolVal(cmp > 0), nil
		case ">=":
			return value.BoolVal(cmp >= 0), nil
		}

	case "+":
		return addValues(l, r)
	case "-":
		return subValues(l, r)
	case "*":
		return mulValues(l, r)
	case "/":
		return divValues(l, r)
	case "%":
		return modValues(l, r)
	}
	return value.Null(), &EvalError{Msg: fmt.Sprintf("unknown operator %q", op)}
}

func addValues(l, r value.Value) (value.Value, error) {
	if l.Kind == value.KindNull {
		return r, nil
	}
	if r.Kind == value.KindNull {
		return l, nil
	}
	switch l.Kind {
	case value.KindNumber:
		if r.Kind != value.KindNumber {
			return value.Null(), &EvalError{Msg: fmt.Sprintf("cannot add %s to number", r.TypeName())}
		}
		return value.NumberVal(l.Number + r.Number), nil
	case value.KindString:
		if r.Kind != value.KindString {
			return value.Null(), &EvalError{Msg: fmt.Sprintf("cannot add %s to string", r.TypeName())}
		}
		return value.StringVal(l.Str + r.Str), nil
	case value.KindList:
		if r.Kind != value.KindList {
			return value.Null(), &EvalError{Msg: fmt.Sprintf("cannot add %s to array", r.TypeName())}
		}
		merged := make([]value.Value, 0, len(l.List)+len(r.List))
		merged = append(merged, l.List...)
		merged = append(merged, r.List...)
		return value.ListVal(merged), nil
	case value.KindMap:
		if r.Kind != value.KindMap {
			return value.Null(), &EvalError{Msg: fmt.Sprintf("cannot add %s to object", r.TypeName())}
		}
		// Merge: r overrides l
		keys := make([]string, len(l.MapKeys))
		copy(keys, l.MapKeys)
		vals := make(map[string]value.Value, len(l.MapVals))
		for k, v := range l.MapVals {
			vals[k] = v
		}
		for _, k := range r.MapKeys {
			if _, exists := vals[k]; !exists {
				keys = append(keys, k)
			}
			vals[k] = r.MapVals[k]
		}
		return value.MapVal(keys, vals), nil
	}
	return value.Null(), &EvalError{Msg: fmt.Sprintf("cannot add %s and %s", l.TypeName(), r.TypeName())}
}

func subValues(l, r value.Value) (value.Value, error) {
	switch l.Kind {
	case value.KindNumber:
		if r.Kind != value.KindNumber {
			return value.Null(), &EvalError{Msg: "subtraction requires numbers"}
		}
		return value.NumberVal(l.Number - r.Number), nil
	case value.KindList:
		if r.Kind != value.KindList {
			return value.Null(), &EvalError{Msg: "array subtraction requires array on right"}
		}
		var result []value.Value
		for _, item := range l.List {
			remove := false
			for _, ri := range r.List {
				if value.Equal(item, ri) {
					remove = true
					break
				}
			}
			if !remove {
				result = append(result, item)
			}
		}
		if result == nil {
			result = []value.Value{}
		}
		return value.ListVal(result), nil
	}
	return value.Null(), &EvalError{Msg: fmt.Sprintf("cannot subtract %s from %s", r.TypeName(), l.TypeName())}
}

func mulValues(l, r value.Value) (value.Value, error) {
	if l.Kind == value.KindNumber && r.Kind == value.KindNumber {
		return value.NumberVal(l.Number * r.Number), nil
	}
	if l.Kind == value.KindString && r.Kind == value.KindNumber {
		n := int(r.Number)
		if n <= 0 {
			return value.Null(), nil
		}
		return value.StringVal(strings.Repeat(l.Str, n)), nil
	}
	if l.Kind == value.KindMap && r.Kind == value.KindMap {
		// Recursive merge
		return recursiveMerge(l, r), nil
	}
	return value.Null(), &EvalError{Msg: fmt.Sprintf("cannot multiply %s and %s", l.TypeName(), r.TypeName())}
}

func recursiveMerge(l, r value.Value) value.Value {
	keys := make([]string, len(l.MapKeys))
	copy(keys, l.MapKeys)
	vals := make(map[string]value.Value, len(l.MapVals))
	for k, v := range l.MapVals {
		vals[k] = v
	}
	for _, k := range r.MapKeys {
		if _, exists := vals[k]; !exists {
			keys = append(keys, k)
		}
		lv := vals[k]
		rv := r.MapVals[k]
		if lv.Kind == value.KindMap && rv.Kind == value.KindMap {
			vals[k] = recursiveMerge(lv, rv)
		} else {
			vals[k] = rv
		}
	}
	return value.MapVal(keys, vals)
}

func divValues(l, r value.Value) (value.Value, error) {
	if l.Kind == value.KindNumber && r.Kind == value.KindNumber {
		if r.Number == 0 {
			return value.Null(), &EvalError{Msg: "division by zero"}
		}
		return value.NumberVal(l.Number / r.Number), nil
	}
	if l.Kind == value.KindString && r.Kind == value.KindString {
		// String split by separator
		parts := strings.Split(l.Str, r.Str)
		items := make([]value.Value, len(parts))
		for i, p := range parts {
			items[i] = value.StringVal(p)
		}
		return value.ListVal(items), nil
	}
	return value.Null(), &EvalError{Msg: fmt.Sprintf("cannot divide %s by %s", l.TypeName(), r.TypeName())}
}

func modValues(l, r value.Value) (value.Value, error) {
	if l.Kind != value.KindNumber || r.Kind != value.KindNumber {
		return value.Null(), &EvalError{Msg: "% requires numbers"}
	}
	if r.Number == 0 {
		return value.Null(), &EvalError{Msg: "modulo by zero"}
	}
	return value.NumberVal(math.Mod(l.Number, r.Number)), nil
}

func (ctx *evalCtx) evalUnaryOp(n query.UnaryOp, input value.Value, emit func(value.Value) error) error {
	return ctx.eval(n.Arg, input, func(v value.Value) error {
		switch n.Op {
		case "not":
			return emit(value.BoolVal(v.IsFalsy()))
		case "-":
			if v.Kind != value.KindNumber {
				return &EvalError{Msg: fmt.Sprintf("cannot negate %s", v.TypeName())}
			}
			return emit(value.NumberVal(-v.Number))
		}
		return &EvalError{Msg: fmt.Sprintf("unknown unary op %q", n.Op)}
	})
}

// --- Control flow -----------------------------------------------------------

func (ctx *evalCtx) evalIf(n query.IfExpr, input value.Value, emit func(value.Value) error) error {
	var condVals []value.Value
	if err := ctx.eval(n.Cond, input, func(v value.Value) error {
		condVals = append(condVals, v)
		return nil
	}); err != nil {
		return err
	}

	for _, cv := range condVals {
		var branch query.Node
		if cv.IsTruthy() {
			branch = n.Then
		} else {
			branch = nil
			for _, elif := range n.ElseIfs {
				var elifConds []value.Value
				if err := ctx.eval(elif.Cond, input, func(v value.Value) error {
					elifConds = append(elifConds, v)
					return nil
				}); err != nil {
					return err
				}
				if len(elifConds) > 0 && elifConds[0].IsTruthy() {
					branch = elif.Then
					break
				}
			}
			if branch == nil {
				if n.Else != nil {
					branch = n.Else
				} else {
					branch = query.Identity{}
				}
			}
		}
		if err := ctx.eval(branch, input, emit); err != nil {
			return err
		}
	}
	return nil
}

func (ctx *evalCtx) evalTryCatch(n query.TryCatch, input value.Value, emit func(value.Value) error) error {
	err := ctx.eval(n.Try, input, emit)
	if err == nil {
		return nil
	}
	// Don't catch break signals or empty signals
	var bs *breakSignal
	if errors.As(err, &bs) {
		return err
	}
	var es emptySignal
	if errors.As(err, &es) {
		return err
	}

	if n.Catch == nil {
		// Swallow error, produce no output
		return nil
	}
	// Catch handler receives the error message as a string
	msg := err.Error()
	return ctx.eval(n.Catch, value.StringVal(msg), emit)
}

func (ctx *evalCtx) evalReduce(n query.Reduce, input value.Value, emit func(value.Value) error) error {
	var acc value.Value
	if err := ctx.eval(n.Init, input, func(v value.Value) error {
		acc = v
		return nil
	}); err != nil {
		return err
	}

	childCtx := ctx.withVar(n.Var, value.Null())
	err := ctx.eval(n.Expr, input, func(item value.Value) error {
		childCtx.vars[n.Var] = item
		return childCtx.eval(n.Update, acc, func(v value.Value) error {
			acc = v
			return nil
		})
	})
	if err != nil {
		return err
	}
	return emit(acc)
}

func (ctx *evalCtx) evalForeach(n query.Foreach, input value.Value, emit func(value.Value) error) error {
	var acc value.Value
	if err := ctx.eval(n.Init, input, func(v value.Value) error {
		acc = v
		return nil
	}); err != nil {
		return err
	}

	childCtx := ctx.withVar(n.Var, value.Null())
	return ctx.eval(n.Expr, input, func(item value.Value) error {
		childCtx.vars[n.Var] = item
		return childCtx.eval(n.Update, acc, func(v value.Value) error {
			acc = v
			if n.Extract != nil {
				return childCtx.eval(n.Extract, acc, emit)
			}
			return emit(acc)
		})
	})
}

func (ctx *evalCtx) evalLabel(n query.Label, input value.Value, emit func(value.Value) error) error {
	err := ctx.eval(n.Expr, input, emit)
	if err == nil {
		return nil
	}
	var bs *breakSignal
	if errors.As(err, &bs) && bs.label == n.Name {
		return nil // caught the break
	}
	return err
}

// --- Update / Del -----------------------------------------------------------

func (ctx *evalCtx) evalUpdate(n query.Update, input value.Value, emit func(value.Value) error) error {
	switch n.Op {
	case "=":
		var newVals []value.Value
		if err := ctx.eval(n.Expr, input, func(v value.Value) error {
			newVals = append(newVals, v)
			return nil
		}); err != nil {
			return err
		}
		for _, nv := range newVals {
			updated, err := setPath(n.Path, input, nv, ctx)
			if err != nil {
				return err
			}
			if err := emit(updated); err != nil {
				return err
			}
		}
		return nil

	case "|=":
		updated, err := updatePath(n.Path, input, func(cur value.Value) (value.Value, error) {
			var result value.Value
			if err := ctx.eval(n.Expr, cur, func(v value.Value) error {
				result = v
				return nil
			}); err != nil {
				return value.Null(), err
			}
			return result, nil
		}, ctx)
		if err != nil {
			return err
		}
		return emit(updated)

	default:
		// +=, -=, *=, /=, //=
		arithOp := strings.TrimSuffix(n.Op, "=")
		updated, err := updatePath(n.Path, input, func(cur value.Value) (value.Value, error) {
			var rhs value.Value
			if err := ctx.eval(n.Expr, input, func(v value.Value) error {
				rhs = v
				return nil
			}); err != nil {
				return value.Null(), err
			}
			if arithOp == "//" {
				if cur.IsFalsy() {
					return rhs, nil
				}
				return cur, nil
			}
			return applyBinOp(arithOp, cur, rhs)
		}, ctx)
		if err != nil {
			return err
		}
		return emit(updated)
	}
}

func (ctx *evalCtx) evalDel(n query.Del, input value.Value, emit func(value.Value) error) error {
	result, err := deletePath(n.Path, input, ctx)
	if err != nil {
		return err
	}
	return emit(result)
}

// setPath sets the value at the given path expression to newVal.
func setPath(pathNode query.Node, root value.Value, newVal value.Value, ctx *evalCtx) (value.Value, error) {
	return modifyPath(pathNode, root, func(_ value.Value) (value.Value, error) {
		return newVal, nil
	}, ctx)
}

// updatePath applies a function to the value at the given path.
func updatePath(pathNode query.Node, root value.Value, fn func(value.Value) (value.Value, error), ctx *evalCtx) (value.Value, error) {
	return modifyPath(pathNode, root, fn, ctx)
}

// modifyPath is a generic path modifier that handles Field, Index, and Pipe chains.
func modifyPath(pathNode query.Node, root value.Value, fn func(value.Value) (value.Value, error), ctx *evalCtx) (value.Value, error) {
	switch p := pathNode.(type) {
	case query.Identity:
		return fn(root)

	case query.Field:
		if root.Kind == value.KindNull {
			root = value.EmptyMap()
		}
		if root.Kind != value.KindMap {
			return value.Null(), &EvalError{Msg: fmt.Sprintf("cannot set field on %s", root.TypeName())}
		}
		cur := root.MapVals[p.Name]
		updated, err := fn(cur)
		if err != nil {
			return value.Null(), err
		}
		return mapSet(root, p.Name, updated), nil

	case query.Index:
		var idxVal value.Value
		if err := ctx.eval(p.Expr, root, func(v value.Value) error { idxVal = v; return nil }); err != nil {
			return value.Null(), err
		}
		if root.Kind == value.KindMap && idxVal.Kind == value.KindString {
			cur := root.MapVals[idxVal.Str]
			updated, err := fn(cur)
			if err != nil {
				return value.Null(), err
			}
			return mapSet(root, idxVal.Str, updated), nil
		}
		if root.Kind == value.KindList && idxVal.Kind == value.KindNumber {
			idx := int(idxVal.Number)
			l := make([]value.Value, len(root.List))
			copy(l, root.List)
			if idx < 0 {
				idx = len(l) + idx
			}
			if idx < 0 || idx >= len(l) {
				return value.Null(), &EvalError{Msg: "index out of range in update"}
			}
			updated, err := fn(l[idx])
			if err != nil {
				return value.Null(), err
			}
			l[idx] = updated
			return value.ListVal(l), nil
		}
		return value.Null(), &EvalError{Msg: "unsupported path in update"}

	case query.Pipe:
		return modifyPath(p.Left, root, func(leftVal value.Value) (value.Value, error) {
			return modifyPath(p.Right, leftVal, fn, ctx)
		}, ctx)

	case query.Iter:
		switch root.Kind {
		case value.KindList:
			items := make([]value.Value, len(root.List))
			for i, item := range root.List {
				updated, err := fn(item)
				if err != nil {
					return value.Null(), err
				}
				items[i] = updated
			}
			return value.ListVal(items), nil
		case value.KindMap:
			keys := make([]string, len(root.MapKeys))
			copy(keys, root.MapKeys)
			vals := make(map[string]value.Value, len(root.MapVals))
			for _, k := range root.MapKeys {
				updated, err := fn(root.MapVals[k])
				if err != nil {
					return value.Null(), err
				}
				vals[k] = updated
			}
			return value.MapVal(keys, vals), nil
		}
		return value.Null(), &EvalError{Msg: "cannot iterate path"}

	default:
		return value.Null(), &EvalError{Msg: fmt.Sprintf("unsupported path expression type %T", pathNode)}
	}
}

func mapSet(m value.Value, key string, val value.Value) value.Value {
	keys := make([]string, len(m.MapKeys))
	copy(keys, m.MapKeys)
	vals := make(map[string]value.Value, len(m.MapVals))
	for k, v := range m.MapVals {
		vals[k] = v
	}
	if _, exists := vals[key]; !exists {
		keys = append(keys, key)
	}
	vals[key] = val
	return value.MapVal(keys, vals)
}

func deletePath(pathNode query.Node, root value.Value, ctx *evalCtx) (value.Value, error) {
	switch p := pathNode.(type) {
	case query.Field:
		if root.Kind != value.KindMap {
			return root, nil
		}
		return mapDelete(root, p.Name), nil

	case query.Index:
		var idxVal value.Value
		if err := ctx.eval(p.Expr, root, func(v value.Value) error { idxVal = v; return nil }); err != nil {
			return value.Null(), err
		}
		if root.Kind == value.KindMap && idxVal.Kind == value.KindString {
			return mapDelete(root, idxVal.Str), nil
		}
		if root.Kind == value.KindList && idxVal.Kind == value.KindNumber {
			idx := int(idxVal.Number)
			if idx < 0 {
				idx = len(root.List) + idx
			}
			if idx < 0 || idx >= len(root.List) {
				return root, nil
			}
			items := make([]value.Value, 0, len(root.List)-1)
			items = append(items, root.List[:idx]...)
			items = append(items, root.List[idx+1:]...)
			return value.ListVal(items), nil
		}
		return root, nil

	case query.Pipe:
		return modifyPath(p.Left, root, func(leftVal value.Value) (value.Value, error) {
			return deletePath(p.Right, leftVal, ctx)
		}, ctx)

	case query.Iter:
		switch root.Kind {
		case value.KindList:
			return value.ListVal([]value.Value{}), nil
		case value.KindMap:
			return value.EmptyMap(), nil
		}
		return root, nil

	default:
		return value.Null(), &EvalError{Msg: fmt.Sprintf("unsupported del path type %T", pathNode)}
	}
}

func mapDelete(m value.Value, key string) value.Value {
	var keys []string
	vals := make(map[string]value.Value, len(m.MapVals))
	for k, v := range m.MapVals {
		vals[k] = v
	}
	for _, k := range m.MapKeys {
		if k != key {
			keys = append(keys, k)
		}
	}
	delete(vals, key)
	if keys == nil {
		keys = []string{}
	}
	return value.MapVal(keys, vals)
}

// --- Helpers ----------------------------------------------------------------

func literalToValue(l query.LiteralVal) value.Value {
	switch l.Kind {
	case query.LitNull:
		return value.Null()
	case query.LitBool:
		return value.BoolVal(l.Bool)
	case query.LitNumber:
		return value.NumberVal(l.Num)
	case query.LitString:
		return value.StringVal(l.Str)
	}
	return value.Null()
}

func (ctx *evalCtx) withVar(name string, val value.Value) *evalCtx {
	newVars := make(Env, len(ctx.vars)+1)
	for k, v := range ctx.vars {
		newVars[k] = v
	}
	newVars[name] = val
	return &evalCtx{vars: newVars, depth: ctx.depth}
}

// sortValues sorts a slice of values using a key function.
func sortValues(items []value.Value, key func(value.Value) (value.Value, error)) error {
	var sortErr error
	sort.SliceStable(items, func(i, j int) bool {
		ki, err := key(items[i])
		if err != nil {
			sortErr = err
			return false
		}
		kj, err := key(items[j])
		if err != nil {
			sortErr = err
			return false
		}
		cmp, err := value.Compare(ki, kj)
		if err != nil {
			sortErr = err
			return false
		}
		return cmp < 0
	})
	return sortErr
}
