package automation

import (
	"fmt"
	"strconv"
	"strings"

	lua "github.com/yuin/gopher-lua"
	"github.com/yuin/gopher-lua/ast"
	"github.com/yuin/gopher-lua/parse"
)

// Limits of the source an automation may have.
const (
	maxCodeBytes = 16 * 1024
	maxASTDepth  = 100
)

// Names the rewrite calls; code may not name anything starting with "__".
// fnDevice declares a device; its argument must be a path in quotes, read before the code runs.
const fnDevice = "device"

const (
	fnConcat   = "__cat"
	fnSetField = "__tset"
	fnNewTable = "__tnew"
	fnNewFunc  = "__fnew"
)

// CheckError is a problem in the code, with the line it is on.
type CheckError struct {
	Line int
	Msg  string
}

func (e *CheckError) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("line %d: %s", e.Line, e.Msg)
	}
	return e.Msg
}

// declared is what the code names in quotes, read before it runs.
type declared struct {
	devices, phrases []string
}

// compile parses code, refuses what automations may not use and rewrites every allocation
// (concatenation, table, closure, table field) into a call that counts it. The AST is for
// clear errors; the boundary is what the environment holds.
func compile(code, name string) (*lua.FunctionProto, declared, error) {
	if len(code) > maxCodeBytes {
		return nil, declared{}, &CheckError{Msg: fmt.Sprintf("code is %d bytes, the limit is %d", len(code), maxCodeBytes)}
	}
	chunk, err := parse.Parse(strings.NewReader(code), name)
	if err != nil {
		return nil, declared{}, &CheckError{Msg: err.Error()}
	}
	r := &rewriter{seen: map[string]bool{}}
	chunk = r.stmts(chunk)
	if r.err != nil {
		return nil, declared{}, r.err
	}
	if r.ownPhrase { // a function of its own, not the trigger
		r.phrases, r.phraseErr = nil, nil
	}
	if r.phraseErr != nil {
		return nil, declared{}, r.phraseErr
	}
	if len(r.devices) > maxDevices {
		return nil, declared{}, &CheckError{Msg: fmt.Sprintf("an automation may use at most %d devices", maxDevices)}
	}
	proto, err := lua.Compile(chunk, name)
	if err != nil {
		return nil, declared{}, &CheckError{Msg: err.Error()}
	}
	return proto, declared{devices: r.devices, phrases: r.phrases}, nil
}

// Devices lists the device paths code declares with device("..."), in order.
func Devices(code string) ([]string, error) {
	_, d, err := compile(code, "automation")
	return d.devices, err
}

type rewriter struct {
	err     *CheckError
	depth   int
	devices []string
	seen    map[string]bool

	funcs     int // functions around the code being read
	phrases   []string
	phraseErr *CheckError
	ownPhrase bool // the code binds the name phrase itself
}

func (r *rewriter) fail(n ast.PositionHolder, format string, args ...any) {
	if r.err == nil {
		r.err = &CheckError{Line: n.Line(), Msg: fmt.Sprintf(format, args...)}
	}
}

func (r *rewriter) name(n ast.PositionHolder, s string) {
	if strings.HasPrefix(s, "__") {
		r.fail(n, "names starting with __ are reserved: %s", s)
	}
}

// bind is name for a name the code gives a value to.
func (r *rewriter) bind(n ast.PositionHolder, s string) {
	r.name(n, s)
	r.ownPhrase = r.ownPhrase || s == fnPhrase
}

func call(n ast.PositionHolder, fn string, args ...ast.Expr) *ast.FuncCallExpr {
	id := &ast.IdentExpr{Value: fn}
	id.SetLine(n.Line())
	c := &ast.FuncCallExpr{Func: id, Args: args, AdjustRet: true}
	c.SetLine(n.Line())
	c.SetLastLine(n.LastLine())
	return c
}

func (r *rewriter) stmts(list []ast.Stmt) []ast.Stmt {
	out := make([]ast.Stmt, 0, len(list))
	for _, s := range list {
		// local function f() keeps f visible in its own body: declare first, assign after.
		if l, ok := s.(*ast.LocalAssignStmt); ok && len(l.Names) == 1 && len(l.Exprs) == 1 {
			if f, ok := l.Exprs[0].(*ast.FunctionExpr); ok {
				r.bind(l, l.Names[0])
				decl := &ast.LocalAssignStmt{Names: l.Names}
				decl.SetLine(l.Line())
				id := &ast.IdentExpr{Value: l.Names[0]}
				id.SetLine(l.Line())
				r.function(f)
				as := &ast.AssignStmt{Lhs: []ast.Expr{id}, Rhs: []ast.Expr{call(l, fnNewFunc, f)}}
				as.SetLine(l.Line())
				out = append(out, decl, as)
				continue
			}
		}
		out = append(out, r.stmt(s))
	}
	return out
}

func (r *rewriter) stmt(s ast.Stmt) ast.Stmt {
	r.depth++
	defer func() { r.depth-- }()
	if r.depth > maxASTDepth {
		r.fail(s, "code is nested too deeply")
		return s
	}
	switch s := s.(type) {
	case *ast.AssignStmt:
		for _, e := range s.Lhs {
			if _, ok := e.(*ast.AttrGetExpr); ok && len(s.Lhs) > 1 {
				r.fail(s, "assign table fields one per line")
				return s
			}
		}
		if f, ok := s.Lhs[0].(*ast.AttrGetExpr); ok && len(s.Rhs) == 1 {
			if k, ok := f.Key.(*ast.StringExpr); ok {
				r.name(s, k.Value)
			}
			fc := &ast.FuncCallStmt{Expr: call(s, fnSetField, r.expr(f.Object), r.expr(f.Key), r.expr(s.Rhs[0]))}
			fc.SetLine(s.Line())
			return fc
		}
		if _, ok := s.Lhs[0].(*ast.AttrGetExpr); ok {
			r.fail(s, "assign one value to a table field")
			return s
		}
		for _, e := range s.Lhs {
			if id, ok := e.(*ast.IdentExpr); ok {
				r.bind(s, id.Value)
			}
		}
		r.exprs(s.Rhs)
	case *ast.LocalAssignStmt:
		for _, n := range s.Names {
			r.bind(s, n)
		}
		r.exprs(s.Exprs)
	case *ast.FuncCallStmt:
		s.Expr = r.expr(s.Expr)
	case *ast.DoBlockStmt:
		s.Stmts = r.stmts(s.Stmts)
	case *ast.WhileStmt:
		r.fail(s, "while loops are not allowed; use every() or a for loop")
	case *ast.RepeatStmt:
		r.fail(s, "repeat loops are not allowed; use every() or a for loop")
	case *ast.GotoStmt, *ast.LabelStmt:
		r.fail(s, "goto is not allowed")
	case *ast.IfStmt:
		s.Condition = r.expr(s.Condition)
		s.Then = r.stmts(s.Then)
		s.Else = r.stmts(s.Else)
	case *ast.NumberForStmt:
		r.bind(s, s.Name)
		s.Init = r.expr(s.Init)
		s.Limit = r.expr(s.Limit)
		if s.Step != nil {
			s.Step = r.expr(s.Step)
		}
		s.Stmts = r.stmts(s.Stmts)
	case *ast.GenericForStmt:
		for _, n := range s.Names {
			r.bind(s, n)
		}
		r.exprs(s.Exprs)
		s.Stmts = r.stmts(s.Stmts)
	case *ast.FuncDefStmt:
		// function a.b() / a:b() define a table field: rewrite into a counted assignment.
		if s.Name.Receiver != nil || isField(s.Name.Func) {
			r.fail(s, "define functions as locals: local function name() ... end")
			return s
		}
		id, ok := s.Name.Func.(*ast.IdentExpr)
		if !ok {
			r.fail(s, "statement not allowed")
			return s
		}
		r.bind(s, id.Value)
		r.function(s.Func)
		as := &ast.AssignStmt{Lhs: []ast.Expr{id}, Rhs: []ast.Expr{call(s, fnNewFunc, s.Func)}}
		as.SetLine(s.Line())
		return as
	case *ast.ReturnStmt:
		r.exprs(s.Exprs)
		// return f() as return (f()): no tail call, so endless recursion hits the stack limit;
		// it returns f's first value only
		if len(s.Exprs) == 1 {
			if c, ok := s.Exprs[0].(*ast.FuncCallExpr); ok {
				c.AdjustRet = true
			}
		}
	case *ast.BreakStmt:
	default:
		r.fail(s, "statement not allowed")
	}
	return s
}

func isField(e ast.Expr) bool {
	_, ok := e.(*ast.AttrGetExpr)
	return ok
}

func (r *rewriter) exprs(list []ast.Expr) {
	for i, e := range list {
		list[i] = r.expr(e)
	}
}

func (r *rewriter) function(f *ast.FunctionExpr) {
	for _, n := range f.ParList.Names {
		r.bind(f, n)
	}
	r.funcs++
	f.Stmts = r.stmts(f.Stmts)
	r.funcs--
}

func (r *rewriter) expr(e ast.Expr) ast.Expr {
	r.depth++
	defer func() { r.depth-- }()
	if r.depth > maxASTDepth {
		r.fail(e, "code is nested too deeply")
		return e
	}
	switch e := e.(type) {
	case *ast.TrueExpr, *ast.FalseExpr, *ast.NilExpr, *ast.NumberExpr, *ast.StringExpr, *ast.Comma3Expr:
	case *ast.IdentExpr:
		r.name(e, e.Value)
	case *ast.AttrGetExpr:
		e.Object = r.expr(e.Object)
		e.Key = r.expr(e.Key)
		if k, ok := e.Key.(*ast.StringExpr); ok {
			r.name(e, k.Value)
		}
	case *ast.TableExpr:
		for _, f := range e.Fields {
			if f.Key != nil {
				r.tableKey(e, f.Key)
			}
			f.Value = r.expr(f.Value)
		}
		return call(e, fnNewTable, e)
	case *ast.FuncCallExpr:
		if id, ok := e.Func.(*ast.IdentExpr); ok && id.Value == fnDevice {
			r.device(e)
		} else if ok && id.Value == fnPhrase {
			r.phrase(e)
		}
		if e.Func != nil {
			e.Func = r.expr(e.Func)
		}
		if e.Receiver != nil {
			e.Receiver = r.expr(e.Receiver)
			r.name(e, e.Method)
		}
		r.exprs(e.Args)
	case *ast.LogicalOpExpr:
		e.Lhs = r.expr(e.Lhs)
		e.Rhs = r.expr(e.Rhs)
	case *ast.RelationalOpExpr:
		e.Lhs = r.expr(e.Lhs)
		e.Rhs = r.expr(e.Rhs)
	case *ast.StringConcatOpExpr:
		return call(e, fnConcat, r.expr(e.Lhs), r.expr(e.Rhs))
	case *ast.ArithmeticOpExpr:
		e.Lhs = r.expr(e.Lhs)
		e.Rhs = r.expr(e.Rhs)
	case *ast.UnaryMinusOpExpr:
		e.Expr = r.expr(e.Expr)
	case *ast.UnaryNotOpExpr:
		e.Expr = r.expr(e.Expr)
	case *ast.UnaryLenOpExpr:
		e.Expr = r.expr(e.Expr)
	case *ast.FunctionExpr:
		r.function(e)
		return call(e, fnNewFunc, e)
	default:
		r.fail(e, "expression not allowed")
	}
	return e
}

// tableKey allows only constant keys in a constructor: a computed key like [1e9] would be
// stored before any check runs. t[k] = v (counted) is the way to use one.
func (r *rewriter) tableKey(n ast.PositionHolder, k ast.Expr) {
	switch k := k.(type) {
	case *ast.StringExpr:
		r.name(n, k.Value)
	case *ast.NumberExpr:
		v, err := strconv.ParseFloat(k.Value, 64)
		if err != nil || v > maxTableIndexJump {
			r.fail(n, "table key %s is too large; set it with t[k] = v", k.Value)
		}
	default:
		r.fail(n, "table keys in { } must be constants; set others with t[k] = v")
	}
}

func (r *rewriter) device(e *ast.FuncCallExpr) {
	if len(e.Args) != 1 {
		r.fail(e, `device() takes one path in quotes: device("CLU212345678.DOU0001")`)
		return
	}
	p, ok := e.Args[0].(*ast.StringExpr)
	if !ok || p.Value == "" || len(p.Value) > 200 {
		r.fail(e, `device() takes one path in quotes: device("CLU212345678.DOU0001")`)
		return
	}
	if !r.seen[p.Value] {
		r.seen[p.Value] = true
		r.devices = append(r.devices, p.Value)
	}
}
