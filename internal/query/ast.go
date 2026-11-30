// Package query provides the lexer, parser, and AST for tfq's jq-style filter language.
package query

import "fmt"

// Node is the common interface for all AST nodes.
type Node interface {
	nodeTag()
	String() string
}

// --- Leaf nodes -------------------------------------------------------------

// Identity: .
type Identity struct{}

func (Identity) nodeTag()        {}
func (Identity) String() string  { return "." }

// Literal: null, true, false, 42, "hello"
type Literal struct{ Val LiteralVal }

func (Literal) nodeTag()       {}
func (l Literal) String() string { return fmt.Sprintf("Literal(%v)", l.Val) }

// LiteralVal holds a typed constant.
type LiteralVal struct {
	Kind LiteralKind
	Num  float64
	Str  string
	Bool bool
}

type LiteralKind int

const (
	LitNull LiteralKind = iota
	LitBool
	LitNumber
	LitString
)

// Var: $name
type Var struct{ Name string }

func (Var) nodeTag()           {}
func (v Var) String() string   { return "$" + v.Name }

// --- Field access -----------------------------------------------------------

// Field: .foo or .["foo"]
type Field struct {
	Name     string
	Optional bool // .foo? syntax (future)
}

func (Field) nodeTag()          {}
func (f Field) String() string  { return "." + f.Name }

// Index: .[0], .[-1], .["key"]
type Index struct {
	Expr Node // the index expression
}

func (Index) nodeTag()          {}
func (i Index) String() string  { return fmt.Sprintf(".[%s]", i.Expr) }

// Slice: .[from:to], .[from:], .[:to], .[:]
type Slice struct {
	From Node // nil means omitted
	To   Node // nil means omitted
}

func (Slice) nodeTag()          {}
func (s Slice) String() string  { return ".[:]" }

// Iter: .[]
type Iter struct{}

func (Iter) nodeTag()           {}
func (Iter) String() string     { return ".[]" }

// RecursiveDescent: ..
type RecursiveDescent struct{}

func (RecursiveDescent) nodeTag()          {}
func (RecursiveDescent) String() string    { return ".." }

// --- Composition ------------------------------------------------------------

// Pipe: a | b
type Pipe struct{ Left, Right Node }

func (Pipe) nodeTag()           {}
func (p Pipe) String() string   { return fmt.Sprintf("(%s | %s)", p.Left, p.Right) }

// Comma: a, b
type Comma struct{ Left, Right Node }

func (Comma) nodeTag()           {}
func (c Comma) String() string   { return fmt.Sprintf("(%s , %s)", c.Left, c.Right) }

// --- Path chaining ----------------------------------------------------------

// Path: .foo.bar, .foo.[0], etc. — left-to-right application of access nodes
type Path struct {
	Head Node   // usually Identity or Field
	Steps []Node // subsequent Field / Index / Iter / Slice steps
}

func (Path) nodeTag()          {}
func (p Path) String() string  { return fmt.Sprintf("Path(%v %v)", p.Head, p.Steps) }

// --- Constructors -----------------------------------------------------------

// ArrayCons: [ expr ]
type ArrayCons struct{ Expr Node }

func (ArrayCons) nodeTag()          {}
func (a ArrayCons) String() string  { return fmt.Sprintf("[%s]", a.Expr) }

// ObjectCons: { key: expr, ... }
type ObjectCons struct{ Fields []ObjField }

func (ObjectCons) nodeTag()          {}
func (o ObjectCons) String() string  { return "{...}" }

// ObjField is a single field in an object constructor.
type ObjField struct {
	// Key is either a bare name (Literal string) or a computed expression (any Node).
	// If IsComputed is true, KeyExpr is used; otherwise Key is a string name.
	Key        string
	KeyExpr    Node
	IsComputed bool
	Val        Node // nil means shorthand: { .foo } == { foo: .foo }
}

// --- Binary operations ------------------------------------------------------

// BinOp: a + b, a == b, a and b, ...
type BinOp struct {
	Op    string
	Left  Node
	Right Node
}

func (BinOp) nodeTag()          {}
func (b BinOp) String() string  { return fmt.Sprintf("(%s %s %s)", b.Left, b.Op, b.Right) }

// UnaryOp: not, -
type UnaryOp struct {
	Op  string
	Arg Node
}

func (UnaryOp) nodeTag()         {}
func (u UnaryOp) String() string { return fmt.Sprintf("(%s %s)", u.Op, u.Arg) }

// Alternative: a // b
type Alternative struct{ Left, Right Node }

func (Alternative) nodeTag()           {}
func (a Alternative) String() string   { return fmt.Sprintf("(%s // %s)", a.Left, a.Right) }

// --- Control flow -----------------------------------------------------------

// IfExpr: if cond then a elif cond2 then b else c end
type IfExpr struct {
	Cond     Node
	Then     Node
	ElseIfs  []ElseIf
	Else     Node // nil means implicit else .
}

type ElseIf struct {
	Cond Node
	Then Node
}

func (IfExpr) nodeTag()         {}
func (IfExpr) String() string   { return "if...end" }

// --- Builtins & function calls ----------------------------------------------

// Call: funcname(args...)
type Call struct {
	Name string
	Args []Node
}

func (Call) nodeTag()           {}
func (c Call) String() string   { return fmt.Sprintf("%s(%d args)", c.Name, len(c.Args)) }

// TryCatch: try expr catch handler
type TryCatch struct {
	Try   Node
	Catch Node // nil means swallow errors
}

func (TryCatch) nodeTag()         {}
func (TryCatch) String() string   { return "try...catch" }

// --- Update (|=, +=, etc.) --------------------------------------------------

// Update: path |= expr
type Update struct {
	Path Node
	Op   string // "=", "|=", "+=", "-=", "*=", "/=", "//="
	Expr Node
}

func (Update) nodeTag()          {}
func (u Update) String() string  { return fmt.Sprintf("%s %s %s", u.Path, u.Op, u.Expr) }

// Del: del(path)
type Del struct{ Path Node }

func (Del) nodeTag()           {}
func (Del) String() string     { return "del(...)" }

// Label: label $out | expr
type Label struct {
	Name string
	Expr Node
}

func (Label) nodeTag()          {}
func (Label) String() string    { return "label...break" }

// Break: break $out
type Break struct{ Name string }

func (Break) nodeTag()          {}
func (Break) String() string    { return "break $" }

// Foreach: foreach expr as $x (init; update; extract)
type Foreach struct {
	Expr    Node
	Var     string
	Init    Node
	Update  Node
	Extract Node // nil means emit each accumulator
}

func (Foreach) nodeTag()        {}
func (Foreach) String() string  { return "foreach" }

// Reduce: reduce expr as $x (init; update)
type Reduce struct {
	Expr   Node
	Var    string
	Init   Node
	Update Node
}

func (Reduce) nodeTag()         {}
func (Reduce) String() string   { return "reduce" }
