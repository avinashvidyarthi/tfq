package query

import (
	"fmt"
	"strconv"
)

// Parse tokenizes and parses a filter string into an AST node.
// Returns exit-code-2 style errors on syntax failures.
func Parse(filter string) (Node, error) {
	lex, err := NewLexer(filter)
	if err != nil {
		return nil, fmt.Errorf("syntax error: %w", err)
	}
	p := &parser{lex: lex}
	node, err := p.parseExpr(0)
	if err != nil {
		return nil, err
	}
	if tok := p.lex.Peek(); tok.Type != TEOF {
		return nil, fmt.Errorf("line %d col %d: unexpected token %q after expression", tok.Line, tok.Column, tok.Val)
	}
	return node, nil
}

// parser is a recursive-descent Pratt parser.
type parser struct {
	lex *Lexer
}

// Operator precedence levels (higher = tighter binding).
const (
	precNone       = 0
	precComma      = 1  // ,
	precPipe       = 2  // |
	precAlt        = 3  // //
	precOr         = 4  // or
	precAnd        = 5  // and
	precComparison = 6  // == != < <= > >=
	precAdd        = 7  // + -
	precMul        = 8  // * / %
	precUnary      = 9  // not -
	precPostfix    = 10 // | (update), field access, index
)

// parseExpr is the main Pratt entry point.
// minPrec is the minimum precedence level for the current context.
func (p *parser) parseExpr(minPrec int) (Node, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}

	for {
		tok := p.lex.Peek()
		prec, rightAssoc := infixPrec(tok)
		if prec <= minPrec {
			break
		}

		p.lex.Next() // consume operator

		switch tok.Type {
		case TPipe:
			// Check for update operators: .foo |= expr
			right, err := p.parseExpr(precPipe - 1)
			if err != nil {
				return nil, err
			}
			left = Pipe{Left: left, Right: right}

		case TComma:
			right, err := p.parseExpr(precComma - 1)
			if err != nil {
				return nil, err
			}
			left = Comma{Left: left, Right: right}

		case TAlt:
			right, err := p.parseExpr(precAlt - 1)
			if err != nil {
				return nil, err
			}
			left = Alternative{Left: left, Right: right}

		case TUpdatePipe, TUpdatePlus, TUpdateMinus, TUpdateStar, TUpdateSlash, TUpdateAlt, TAssign:
			op := tok.Val
			right, err := p.parseExpr(precNone)
			if err != nil {
				return nil, err
			}
			left = Update{Path: left, Op: op, Expr: right}

		case TPlus, TMinus, TStar, TSlash, TPercent:
			right, err := p.parseExpr(prec - boolToInt(rightAssoc))
			if err != nil {
				return nil, err
			}
			left = BinOp{Op: tok.Val, Left: left, Right: right}

		case TEq, TNotEq, TLt, TLtEq, TGt, TGtEq:
			right, err := p.parseExpr(prec - boolToInt(rightAssoc))
			if err != nil {
				return nil, err
			}
			left = BinOp{Op: tok.Val, Left: left, Right: right}

		case TIdent:
			switch tok.Val {
			case "and":
				right, err := p.parseExpr(precAnd - 1)
				if err != nil {
					return nil, err
				}
				left = BinOp{Op: "and", Left: left, Right: right}
			case "or":
				right, err := p.parseExpr(precOr - 1)
				if err != nil {
					return nil, err
				}
				left = BinOp{Op: "or", Left: left, Right: right}
			default:
				// Not an infix operator — stop.
				p.lex.idx-- // un-consume
				return left, nil
			}

		default:
			p.lex.idx-- // un-consume
			return left, nil
		}
	}
	return left, nil
}

func boolToInt(b bool) int {
	if b {
		return 0
	}
	return 1
}

// infixPrec returns the infix precedence for a token (0 = not infix).
func infixPrec(tok Token) (prec int, rightAssoc bool) {
	switch tok.Type {
	case TComma:
		return precComma, false
	case TPipe:
		return precPipe, false
	case TAlt:
		return precAlt, false
	case TUpdatePipe, TUpdatePlus, TUpdateMinus, TUpdateStar, TUpdateSlash, TUpdateAlt, TAssign:
		return precPipe, true
	case TEq, TNotEq, TLt, TLtEq, TGt, TGtEq:
		return precComparison, false
	case TPlus, TMinus:
		return precAdd, false
	case TStar, TSlash, TPercent:
		return precMul, false
	case TIdent:
		switch tok.Val {
		case "and":
			return precAnd, false
		case "or":
			return precOr, false
		}
	}
	return 0, false
}

// parseUnary handles prefix operators and then delegates to parsePostfix.
func (p *parser) parseUnary() (Node, error) {
	tok := p.lex.Peek()
	switch {
	case tok.Type == TIdent && tok.Val == "not":
		p.lex.Next()
		arg, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return UnaryOp{Op: "not", Arg: arg}, nil

	case tok.Type == TMinus:
		p.lex.Next()
		arg, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return UnaryOp{Op: "-", Arg: arg}, nil
	}
	return p.parsePostfix()
}

// parsePostfix handles postfix path steps: .foo, .[0], .[], ?
func (p *parser) parsePostfix() (Node, error) {
	node, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}

	for {
		tok := p.lex.Peek()
		switch tok.Type {
		case TDot:
			// Could be .foo or .["key"] chained after an expression
			// Only consume if followed by ident or string (not .. or alone)
			next := p.lex.PeekAt(1)
			if next.Type == TIdent || next.Type == TString {
				p.lex.Next() // consume .
				step, err := p.parseFieldStep()
				if err != nil {
					return nil, err
				}
				node = Pipe{Left: node, Right: step}
			} else if next.Type == TLBracket {
				p.lex.Next() // consume .
				step, err := p.parseIndexStep()
				if err != nil {
					return nil, err
				}
				node = Pipe{Left: node, Right: step}
			} else {
				return node, nil
			}

		case TLBracket:
			// standalone [expr] after an expression — index/slice/iter
			step, err := p.parseIndexStep()
			if err != nil {
				return nil, err
			}
			node = Pipe{Left: node, Right: step}

		case TQuestion:
			p.lex.Next()
			node = TryCatch{Try: node, Catch: nil}

		default:
			return node, nil
		}
	}
}

// parsePrimary parses the primary expression without postfix.
func (p *parser) parsePrimary() (Node, error) {
	tok := p.lex.Peek()

	switch tok.Type {
	case TNull:
		p.lex.Next()
		return Literal{Val: LiteralVal{Kind: LitNull}}, nil

	case TTrue:
		p.lex.Next()
		return Literal{Val: LiteralVal{Kind: LitBool, Bool: true}}, nil

	case TFalse:
		p.lex.Next()
		return Literal{Val: LiteralVal{Kind: LitBool, Bool: false}}, nil

	case TNumber:
		p.lex.Next()
		f, err := strconv.ParseFloat(tok.Val, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid number %q", tok.Val)
		}
		return Literal{Val: LiteralVal{Kind: LitNumber, Num: f}}, nil

	case TString:
		p.lex.Next()
		return Literal{Val: LiteralVal{Kind: LitString, Str: tok.Val}}, nil

	case TVar:
		p.lex.Next()
		return Var{Name: tok.Val}, nil

	case TDot:
		return p.parseDotExpr()

	case TDotDot:
		p.lex.Next()
		return RecursiveDescent{}, nil

	case TLBracket:
		return p.parseArrayCons()

	case TLBrace:
		return p.parseObjectCons()

	case TLParen:
		p.lex.Next()
		inner, err := p.parseExpr(0)
		if err != nil {
			return nil, err
		}
		if _, err := p.lex.Expect(TRParen); err != nil {
			return nil, err
		}
		return inner, nil

	case TIdent:
		return p.parseIdentOrCall()

	default:
		return nil, fmt.Errorf("line %d col %d: unexpected token %q", tok.Line, tok.Column, tok.Val)
	}
}

// parseDotExpr handles all forms starting with '.':
//
//	.          → Identity
//	.foo       → Field
//	."foo-bar" → Field with quoted name
//	.[]        → Iter
//	.[expr]    → Index or Slice
//	..         → RecursiveDescent (handled in parsePrimary)
func (p *parser) parseDotExpr() (Node, error) {
	dot := p.lex.Next() // consume '.'
	_ = dot

	tok := p.lex.Peek()
	switch tok.Type {
	case TIdent:
		return p.parseFieldStep()

	case TString:
		p.lex.Next()
		return Field{Name: tok.Val}, nil

	case TLBracket:
		return p.parseIndexStep()

	default:
		// bare '.' → identity
		return Identity{}, nil
	}
}

// parseFieldStep parses 'ident' (after the dot has been consumed).
func (p *parser) parseFieldStep() (Node, error) {
	tok := p.lex.Next()
	if tok.Type != TIdent && tok.Type != TString {
		return nil, fmt.Errorf("line %d col %d: expected field name, got %q", tok.Line, tok.Column, tok.Val)
	}
	return Field{Name: tok.Val}, nil
}

// parseIndexStep parses '[expr]', '[expr:expr]', '[:]' after the dot.
func (p *parser) parseIndexStep() (Node, error) {
	if _, err := p.lex.Expect(TLBracket); err != nil {
		return nil, err
	}

	tok := p.lex.Peek()

	// .[] — iterator
	if tok.Type == TRBracket {
		p.lex.Next()
		return Iter{}, nil
	}

	// Check for slice: .[:n] or .[m:] or .[m:n]
	if tok.Type == TColon {
		p.lex.Next() // consume ':'
		if p.lex.Peek().Type == TRBracket {
			p.lex.Next()
			return Slice{From: nil, To: nil}, nil
		}
		to, err := p.parseExpr(precComma) // stop before comma
		if err != nil {
			return nil, err
		}
		if _, err := p.lex.Expect(TRBracket); err != nil {
			return nil, err
		}
		return Slice{From: nil, To: to}, nil
	}

	// Parse the first expression
	expr, err := p.parseExpr(precComma)
	if err != nil {
		return nil, err
	}

	// Might be a slice: .[m:n]
	if p.lex.Peek().Type == TColon {
		p.lex.Next() // consume ':'
		if p.lex.Peek().Type == TRBracket {
			p.lex.Next()
			return Slice{From: expr, To: nil}, nil
		}
		to, err := p.parseExpr(precComma)
		if err != nil {
			return nil, err
		}
		if _, err := p.lex.Expect(TRBracket); err != nil {
			return nil, err
		}
		return Slice{From: expr, To: to}, nil
	}

	if _, err := p.lex.Expect(TRBracket); err != nil {
		return nil, err
	}
	return Index{Expr: expr}, nil
}

// parseArrayCons parses [ expr ].
func (p *parser) parseArrayCons() (Node, error) {
	p.lex.Next() // consume '['
	if p.lex.Peek().Type == TRBracket {
		p.lex.Next()
		return ArrayCons{Expr: nil}, nil
	}
	inner, err := p.parseExpr(0)
	if err != nil {
		return nil, err
	}
	if _, err := p.lex.Expect(TRBracket); err != nil {
		return nil, err
	}
	return ArrayCons{Expr: inner}, nil
}

// parseObjectCons parses { key: expr, ... }.
func (p *parser) parseObjectCons() (Node, error) {
	p.lex.Next() // consume '{'
	var fields []ObjField

	for p.lex.Peek().Type != TRBrace {
		if len(fields) > 0 {
			if p.lex.Peek().Type == TComma {
				p.lex.Next()
			}
			if p.lex.Peek().Type == TRBrace {
				break
			}
		}

		field, err := p.parseObjField()
		if err != nil {
			return nil, err
		}
		fields = append(fields, field)
	}

	if _, err := p.lex.Expect(TRBrace); err != nil {
		return nil, err
	}
	return ObjectCons{Fields: fields}, nil
}

// parseObjField parses one field in an object constructor.
func (p *parser) parseObjField() (ObjField, error) {
	tok := p.lex.Peek()

	// Computed key: (.expr): val
	if tok.Type == TLParen {
		p.lex.Next()
		keyExpr, err := p.parseExpr(0)
		if err != nil {
			return ObjField{}, err
		}
		if _, err := p.lex.Expect(TRParen); err != nil {
			return ObjField{}, err
		}
		if _, err := p.lex.Expect(TColon); err != nil {
			return ObjField{}, err
		}
		val, err := p.parseExpr(precComma)
		if err != nil {
			return ObjField{}, err
		}
		return ObjField{IsComputed: true, KeyExpr: keyExpr, Val: val}, nil
	}

	// String key: "foo": val
	if tok.Type == TString {
		p.lex.Next()
		if p.lex.Peek().Type != TColon {
			// Shorthand { "foo" } not standard jq; require colon
			return ObjField{}, fmt.Errorf("line %d col %d: expected ':' after key", tok.Line, tok.Column)
		}
		p.lex.Next() // consume ':'
		val, err := p.parseExpr(precComma)
		if err != nil {
			return ObjField{}, err
		}
		return ObjField{Key: tok.Val, Val: val}, nil
	}

	// Bare ident key: foo: val  or shorthand foo (no colon → {foo} = {foo:.foo})
	if tok.Type == TIdent {
		p.lex.Next()
		if p.lex.Peek().Type == TColon {
			p.lex.Next() // consume ':'
			val, err := p.parseExpr(precComma)
			if err != nil {
				return ObjField{}, err
			}
			return ObjField{Key: tok.Val, Val: val}, nil
		}
		// Shorthand: { foo } → { foo: .foo }
		return ObjField{Key: tok.Val, Val: Pipe{Left: Identity{}, Right: Field{Name: tok.Val}}}, nil
	}

	return ObjField{}, fmt.Errorf("line %d col %d: expected object key, got %q", tok.Line, tok.Column, tok.Val)
}

// parseIdentOrCall parses a bare identifier (keyword or builtin call).
func (p *parser) parseIdentOrCall() (Node, error) {
	tok := p.lex.Next()
	name := tok.Val

	switch name {
	case "if":
		return p.parseIf()
	case "try":
		return p.parseTryCatch()
	case "reduce":
		return p.parseReduce()
	case "foreach":
		return p.parseForeach()
	case "label":
		return p.parseLabel()
	case "break":
		vtok, err := p.lex.Expect(TVar)
		if err != nil {
			return nil, err
		}
		return Break{Name: vtok.Val}, nil
	case "def":
		// Skip function definitions at top-level for v1 (not supported).
		return nil, fmt.Errorf("line %d col %d: 'def' is not supported in v1", tok.Line, tok.Column)
	}

	// Builtin function call: name or name(args; args)
	if p.lex.Peek().Type == TLParen {
		return p.parseCall(name)
	}

	// Bare identifier — treat as a no-arg builtin call.
	return Call{Name: name, Args: nil}, nil
}

func (p *parser) parseCall(name string) (Node, error) {
	p.lex.Next() // consume '('
	var args []Node
	if p.lex.Peek().Type != TRParen {
		for {
			arg, err := p.parseExpr(precComma) // args separated by ; not ,
			if err != nil {
				return nil, err
			}
			args = append(args, arg)
			if p.lex.Peek().Type == TSemicolon {
				p.lex.Next()
				continue
			}
			break
		}
	}
	if _, err := p.lex.Expect(TRParen); err != nil {
		return nil, err
	}
	return Call{Name: name, Args: args}, nil
}

func (p *parser) parseIf() (Node, error) {
	cond, err := p.parseExpr(0)
	if err != nil {
		return nil, err
	}
	if tok := p.lex.Next(); tok.Type != TIdent || tok.Val != "then" {
		return nil, fmt.Errorf("line %d col %d: expected 'then'", tok.Line, tok.Column)
	}
	then, err := p.parseExpr(0)
	if err != nil {
		return nil, err
	}

	ifNode := IfExpr{Cond: cond, Then: then}

	for {
		tok := p.lex.Peek()
		if tok.Type == TIdent && tok.Val == "elif" {
			p.lex.Next()
			ec, err := p.parseExpr(0)
			if err != nil {
				return nil, err
			}
			if tok2 := p.lex.Next(); tok2.Type != TIdent || tok2.Val != "then" {
				return nil, fmt.Errorf("expected 'then'")
			}
			et, err := p.parseExpr(0)
			if err != nil {
				return nil, err
			}
			ifNode.ElseIfs = append(ifNode.ElseIfs, ElseIf{Cond: ec, Then: et})
			continue
		}
		if tok.Type == TIdent && tok.Val == "else" {
			p.lex.Next()
			el, err := p.parseExpr(0)
			if err != nil {
				return nil, err
			}
			ifNode.Else = el
		}
		break
	}

	if tok := p.lex.Next(); tok.Type != TIdent || tok.Val != "end" {
		return nil, fmt.Errorf("line %d col %d: expected 'end'", tok.Line, tok.Column)
	}
	return ifNode, nil
}

func (p *parser) parseTryCatch() (Node, error) {
	body, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	tc := TryCatch{Try: body}
	if tok := p.lex.Peek(); tok.Type == TIdent && tok.Val == "catch" {
		p.lex.Next()
		handler, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		tc.Catch = handler
	}
	return tc, nil
}

func (p *parser) parseReduce() (Node, error) {
	expr, err := p.parseExpr(precPipe)
	if err != nil {
		return nil, err
	}
	if tok := p.lex.Next(); tok.Type != TIdent || tok.Val != "as" {
		return nil, fmt.Errorf("expected 'as' in reduce")
	}
	vtok, err := p.lex.Expect(TVar)
	if err != nil {
		return nil, err
	}
	if _, err := p.lex.Expect(TLParen); err != nil {
		return nil, err
	}
	init, err := p.parseExpr(precComma)
	if err != nil {
		return nil, err
	}
	if _, err := p.lex.Expect(TSemicolon); err != nil {
		return nil, err
	}
	update, err := p.parseExpr(0)
	if err != nil {
		return nil, err
	}
	if _, err := p.lex.Expect(TRParen); err != nil {
		return nil, err
	}
	return Reduce{Expr: expr, Var: vtok.Val, Init: init, Update: update}, nil
}

func (p *parser) parseForeach() (Node, error) {
	expr, err := p.parseExpr(precPipe)
	if err != nil {
		return nil, err
	}
	if tok := p.lex.Next(); tok.Type != TIdent || tok.Val != "as" {
		return nil, fmt.Errorf("expected 'as' in foreach")
	}
	vtok, err := p.lex.Expect(TVar)
	if err != nil {
		return nil, err
	}
	if _, err := p.lex.Expect(TLParen); err != nil {
		return nil, err
	}
	init, err := p.parseExpr(precComma)
	if err != nil {
		return nil, err
	}
	if _, err := p.lex.Expect(TSemicolon); err != nil {
		return nil, err
	}
	update, err := p.parseExpr(precComma)
	if err != nil {
		return nil, err
	}
	var extract Node
	if p.lex.Peek().Type == TSemicolon {
		p.lex.Next()
		extract, err = p.parseExpr(0)
		if err != nil {
			return nil, err
		}
	}
	if _, err := p.lex.Expect(TRParen); err != nil {
		return nil, err
	}
	return Foreach{Expr: expr, Var: vtok.Val, Init: init, Update: update, Extract: extract}, nil
}

func (p *parser) parseLabel() (Node, error) {
	vtok, err := p.lex.Expect(TVar)
	if err != nil {
		return nil, err
	}
	if tok := p.lex.Next(); tok.Type != TPipe {
		return nil, fmt.Errorf("expected '|' after label $%s", vtok.Val)
	}
	body, err := p.parseExpr(0)
	if err != nil {
		return nil, err
	}
	return Label{Name: vtok.Val, Expr: body}, nil
}
