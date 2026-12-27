package generator

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// maxShiftLeft caps a left shift so a malformed source can't ask for an enormous allocation
	maxShiftLeft = 512
	// maxShiftRight bounds a right shift count, which only has to reach past the width of the value;
	// no constant comes near it, and it keeps the count in range of uint
	maxShiftRight = 1 << 20
)

// intTypeInfo describes the width and signedness of a builtin integer type
type intTypeInfo struct {
	bits   int
	signed bool
}

// intTypes maps builtin integer type names to their width. int, uint and uintptr are sized as 64 bit,
// which is the widest they can be on a supported platform.
var intTypes = map[string]intTypeInfo{
	"int":     {bits: 64, signed: true},
	"int8":    {bits: 8, signed: true},
	"int16":   {bits: 16, signed: true},
	"int32":   {bits: 32, signed: true},
	"int64":   {bits: 64, signed: true},
	"rune":    {bits: 32, signed: true},
	"uint":    {bits: 64, signed: false},
	"uint8":   {bits: 8, signed: false},
	"uint16":  {bits: 16, signed: false},
	"uint32":  {bits: 32, signed: false},
	"uint64":  {bits: 64, signed: false},
	"uintptr": {bits: 64, signed: false},
	"byte":    {bits: 8, signed: false},
}

// typedValue is a constant value together with the builtin type it carries. the type is empty
// for an untyped constant, it only becomes known through a conversion, a typed declaration or len, which is
// an int, and it matters for ^x, which complements within the width of its operand.
type typedValue struct {
	value constant.Value
	typ   string
	guess bool // an operator needed a type that is not known or files differ, so the compiler can have another value
}

// unknownType is the type of a constant whose declared type doesn't resolve to a builtin one, a type of
// another package for example
const unknownType = "?"

// archSizedUnsigned are the unsigned types whose width is set by the target architecture, which makes
// their complement a different value on a 32 and a 64 bit target
var archSizedUnsigned = map[string]bool{"uint": true, "uintptr": true}

// floatTypes are the builtin floating point types, they take part in constant arithmetic but the
// value of an enum has to come out of it as an integer
var floatTypes = map[string]bool{"float32": true, "float64": true}

// constDecl is a constant declaration together with the iota value in effect where it appears
type constDecl struct {
	ident   *ast.Ident
	spec    *ast.ValueSpec // comments belong to this spec even when the expression is inherited
	expr    ast.Expr       // expression to evaluate, inherited from the previous spec when omitted
	typ     string         // type name of the declaration, empty when untyped
	iotaVal int64          // iota value of the spec holding this declaration
}

// constResolver evaluates constant expressions with go/constant, which keeps values exact and covers
// every operator the language allows on integer constants. it holds the constants and types declared
// at package level so enum values can refer to them.
type constResolver struct {
	prefix    string                // what the names of the enum's constants start with
	matches   []constDecl           // enum declarations in source order, including repeated names
	decls     map[string]constDecl  // constant name to its defining expression
	types     map[string]string     // declared type name to the type it is defined as, empty if it is not a plain name
	texts     map[string]string     // text of the last declaration of a constant or type
	differs   map[string]bool       // constants and types that files declare with different texts, for different platforms
	cache     map[string]typedValue // already resolved constants
	resolving map[string]struct{}   // names being resolved, to detect reference cycles
}

// newConstResolver makes an empty resolver, files are added with addFile
func newConstResolver(prefix string) *constResolver {
	return &constResolver{
		prefix:    prefix,
		decls:     map[string]constDecl{},
		types:     map[string]string{},
		texts:     map[string]string{},
		differs:   map[string]bool{},
		cache:     map[string]typedValue{},
		resolving: map[string]struct{}{},
	}
}

// addFile records the package level constant and type declarations of a single file. declarations
// inside a function are left out, they are not in scope for the enum constants and would shadow the
// package level ones of the same name.
func (r *constResolver) addFile(file *ast.File) {
	for _, d := range file.Decls {
		decl, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		switch decl.Tok {
		case token.TYPE:
			for _, spec := range decl.Specs {
				tspec, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				if ident, ok := ast.Unparen(tspec.Type).(*ast.Ident); ok {
					r.types[tspec.Name.Name] = ident.Name
				} else if _, ok := r.types[tspec.Name.Name]; !ok { // another file may declare it for another platform
					r.types[tspec.Name.Name] = ""
				}
				r.compareText(tspec.Name.Name, types.ExprString(tspec.Type))
			}
		case token.CONST:
			r.addConstBlock(decl)
		}
	}
}

// addConstBlock records every constant of a single package level const block, and those of the enum also as matches
func (r *constResolver) addConstBlock(decl *ast.GenDecl) {
	var values []ast.Expr
	var typ, typText string
	for i, spec := range decl.Specs {
		vspec, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}

		// an omitted expression list repeats the previous list and type, with the current iota
		if len(vspec.Values) > 0 {
			values, typ, typText = vspec.Values, typeName(vspec.Type), types.ExprString(vspec.Type)
		}

		if !decl.Lparen.IsValid() { // the parser leaves the comment above a single const on the declaration
			vspec.Doc = decl.Doc
		}

		for j, name := range vspec.Names {
			if name.Name == "_" {
				continue
			}
			d := constDecl{ident: name, spec: vspec, typ: typ, iotaVal: int64(i)}
			if j < len(values) {
				d.expr = values[j]
			}
			if strings.HasPrefix(name.Name, r.prefix) {
				r.matches = append(r.matches, d)
			}
			// references use the first declaration with a value
			if _, exists := r.decls[name.Name]; !exists && d.expr != nil {
				r.decls[name.Name] = d
			}
			text := typText + " = " + types.ExprString(d.expr)
			if strings.Contains(text, "iota") {
				text += fmt.Sprintf(" at %d", i)
			}
			r.compareText(name.Name, text)
		}
	}
}

// compareText finds constants and types with different declarations
func (r *constResolver) compareText(name, text string) {
	if name == "_" { // one file can have several
		return
	}
	if last, ok := r.texts[name]; ok && last != text {
		r.differs[name] = true
	}
	r.texts[name] = text
}

// typeName returns the name of a declared type, empty for a constant without one
func typeName(expr ast.Expr) string {
	switch e := ast.Unparen(expr).(type) {
	case nil:
		return ""
	case *ast.Ident:
		return e.Name
	}
	return unknownType
}

// builtinOf resolves a type name to the builtin number or string type it is defined as, empty when it is
// neither or the definition is not visible. a type declared by the package is followed first, it
// shadows a builtin of the same name.
func (r *constResolver) builtinOf(name string) string {
	seen := map[string]struct{}{}
	for name != "" {
		if _, ok := seen[name]; ok {
			return "" // a cycle, which does not compile either
		}
		seen[name] = struct{}{}
		if next, ok := r.types[name]; ok {
			name = next
			continue
		}
		if _, ok := intTypes[name]; ok {
			return name
		}
		if floatTypes[name] || name == "string" {
			return name
		}
		return ""
	}
	return ""
}

// typeDiffers reports whether files define the type, or one it is defined as, in different ways
func (r *constResolver) typeDiffers(name string) bool {
	for range r.types { // as many steps at most
		if r.differs[name] {
			return true
		}
		name = r.types[name]
	}
	return false
}

// resolve evaluates a constant by name
func (r *constResolver) resolve(name string) (typedValue, error) {
	if v, ok := r.cache[name]; ok {
		return v, nil
	}
	decl, ok := r.decls[name]
	if !ok {
		return typedValue{}, fmt.Errorf("unknown constant %s", name)
	}
	if _, ok := r.resolving[name]; ok {
		return typedValue{}, fmt.Errorf("constant %s refers to itself", name)
	}
	r.resolving[name] = struct{}{}
	defer delete(r.resolving, name)

	v, err := r.eval(decl.expr, decl.iotaVal)
	if err != nil {
		return typedValue{}, fmt.Errorf("constant %s: %w", name, err)
	}
	if v, err = r.declare(v, decl.typ); err != nil {
		return typedValue{}, fmt.Errorf("constant %s: %w", name, err)
	}
	v.guess = v.guess || r.differs[name]
	r.cache[name] = v
	return v, nil
}

// declare gives a value the type of its declaration. if that doesn't resolve, a typed value keeps its type and an
// untyped one gets unknownType.
func (r *constResolver) declare(v typedValue, name string) (typedValue, error) {
	if name == "" {
		return v, nil
	}
	v.guess = v.guess || r.typeDiffers(name)
	if typ := r.builtinOf(name); typ != "" {
		return r.convert(v, typ)
	}
	if v.typ == "" { // a typed value can only be declared with its own type, under another name
		v.typ = unknownType
	}
	return v, nil
}

// evalInt evaluates a constant expression declared with the given type to its exact integer value. the
// declared type matters, a float one holds the value at the width of its type.
func (r *constResolver) evalInt(expr ast.Expr, declaredType string, iotaVal int64) (typedValue, error) {
	v, err := r.eval(expr, iotaVal)
	if err != nil {
		return typedValue{}, err
	}
	if v, err = r.declare(v, declaredType); err != nil {
		return typedValue{}, err
	}
	v.value, err = toInt(v.value)
	return v, err
}

// eval evaluates a constant expression with the given iota value
func (r *constResolver) eval(expr ast.Expr, iotaVal int64) (typedValue, error) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		v, err := literalValue(e)
		return typedValue{value: v}, err
	case *ast.Ident:
		if e.Name == "iota" {
			return typedValue{value: constant.MakeInt64(iotaVal)}, nil
		}
		return r.resolve(e.Name)
	case *ast.ParenExpr:
		return r.eval(e.X, iotaVal)
	case *ast.UnaryExpr:
		return r.evalUnary(e, iotaVal)
	case *ast.BinaryExpr:
		return r.evalBinary(e, iotaVal)
	case *ast.CallExpr:
		return r.evalCall(e, iotaVal)
	}
	return typedValue{}, fmt.Errorf("unsupported expression %T", expr)
}

// evalUnary evaluates +x, -x and ^x. the complement of a typed unsigned operand is taken within the
// width of its type, so ^perm(0) of a uint8 based type is 255 rather than -1
func (r *constResolver) evalUnary(e *ast.UnaryExpr, iotaVal int64) (typedValue, error) {
	x, err := r.eval(e.X, iotaVal)
	if err != nil {
		return typedValue{}, err
	}

	switch e.Op {
	case token.ADD, token.SUB:
		if err := requireNumeric(x.value); err != nil {
			return typedValue{}, err
		}
		x.value = constant.UnaryOp(e.Op, x.value, 0)
		return x, nil
	case token.XOR:
		v, err := toInt(x.value)
		if err != nil {
			return typedValue{}, err
		}
		prec := 0
		if info, ok := intTypes[x.typ]; ok && !info.signed {
			if archSizedUnsigned[x.typ] {
				// ^uint(0) is 2^32-1 on a 32 bit target and 2^64-1 on a 64 bit one, there is no
				// single value to write into the generated code
				return typedValue{}, fmt.Errorf("complement of %s depends on the target architecture", x.typ)
			}
			prec = info.bits
		}
		x.value = constant.UnaryOp(e.Op, v, uint(prec))
		x.guess = x.guess || x.typ == unknownType
		return x, nil
	}
	return typedValue{}, fmt.Errorf("unsupported unary operator %s", e.Op)
}

// evalBinary evaluates the arithmetic and bitwise operators defined for integer constants
func (r *constResolver) evalBinary(e *ast.BinaryExpr, iotaVal int64) (typedValue, error) {
	x, err := r.eval(e.X, iotaVal)
	if err != nil {
		return typedValue{}, err
	}

	if e.Op == token.SHL || e.Op == token.SHR {
		return r.evalShift(e, x, iotaVal)
	}

	y, err := r.eval(e.Y, iotaVal)
	if err != nil {
		return typedValue{}, err
	}

	if e.Op == token.ADD && x.value.Kind() == constant.String && y.value.Kind() == constant.String {
		return typedValue{value: constant.BinaryOp(x.value, e.Op, y.value), guess: x.guess || y.guess}, nil
	}

	typ := operandType(x.typ, y.typ)

	// a typed operand decides the type of the operation, the other one is converted to it. that is
	// what makes x / 2.0 an integer division when x is a typed integer.
	guess := x.guess || y.guess
	if typ != "" && typ != "string" && typ != unknownType {
		if x, err = r.convert(x, typ); err != nil {
			return typedValue{}, err
		}
		if y, err = r.convert(y, typ); err != nil {
			return typedValue{}, err
		}
	}

	switch e.Op {
	case token.ADD, token.SUB, token.MUL, token.QUO:
		if err := requireNumeric(x.value); err != nil {
			return typedValue{}, err
		}
		if err := requireNumeric(y.value); err != nil {
			return typedValue{}, err
		}
		op := e.Op
		if e.Op == token.QUO {
			if constant.Sign(y.value) == 0 {
				return typedValue{}, fmt.Errorf("division by zero")
			}
			if x.value.Kind() == constant.Int && y.value.Kind() == constant.Int {
				op = token.QUO_ASSIGN // division of two integers is integer division, plain QUO yields a rational
			}
			guess = guess || typ == unknownType // an integer type drops the remainder, a float one keeps it
		}
		v := constant.BinaryOp(x.value, op, y.value)
		if floatTypes[typ] {
			v = roundFloat(v, typ) // a typed float holds every result at the width of its type
		}
		return typedValue{value: v, typ: typ, guess: guess}, nil
	case token.REM, token.AND, token.OR, token.XOR, token.AND_NOT:
		xv, err := toInt(x.value)
		if err != nil {
			return typedValue{}, err
		}
		yv, err := toInt(y.value)
		if err != nil {
			return typedValue{}, err
		}
		if e.Op == token.REM && constant.Sign(yv) == 0 {
			return typedValue{}, fmt.Errorf("division by zero")
		}
		return typedValue{value: constant.BinaryOp(xv, e.Op, yv), typ: typ, guess: guess}, nil
	}
	return typedValue{}, fmt.Errorf("unsupported binary operator %s", e.Op)
}

// operandType picks the type of an operation on two operands, a typed one decides over an untyped one
func operandType(x, y string) string {
	if x == "" || x == unknownType && y != "" {
		return y
	}
	return x
}

// evalShift evaluates x << n and x >> n
func (r *constResolver) evalShift(e *ast.BinaryExpr, x typedValue, iotaVal int64) (typedValue, error) {
	xv, err := toInt(x.value)
	if err != nil {
		return typedValue{}, err
	}
	y, err := r.evalInt(e.Y, "", iotaVal)
	if err != nil {
		return typedValue{}, err
	}
	if constant.Sign(y.value) < 0 {
		return typedValue{}, fmt.Errorf("negative shift count %s", y.value.ExactString())
	}
	count, exact := constant.Uint64Val(y.value)
	switch {
	case e.Op == token.SHL && (!exact || count > maxShiftLeft):
		return typedValue{}, fmt.Errorf("shift count %s is too large", y.value.ExactString())
	case e.Op == token.SHR && (!exact || count > maxShiftRight):
		// shifting further than the value is wide keeps giving the same result
		count = maxShiftRight
	}
	return typedValue{value: constant.Shift(xv, e.Op, uint(count)), typ: x.typ, guess: x.guess || y.guess}, nil
}

// evalCall evaluates a conversion such as status(3) or uint8(1 << 2), and the constant builtins
func (r *constResolver) evalCall(e *ast.CallExpr, iotaVal int64) (typedValue, error) {
	ident, ok := ast.Unparen(e.Fun).(*ast.Ident)
	if !ok {
		return typedValue{}, fmt.Errorf("unsupported call expression")
	}

	if !r.shadowed(ident.Name) {
		switch ident.Name {
		case "len":
			return r.evalLen(e, iotaVal)
		case "min", "max":
			return r.evalMinMax(e, ident.Name, iotaVal)
		}
	}

	if len(e.Args) != 1 {
		return typedValue{}, fmt.Errorf("unsupported call expression")
	}
	typ := r.builtinOf(ident.Name)
	if typ == "" {
		return typedValue{}, fmt.Errorf("unsupported call to %s", ident.Name)
	}
	v, err := r.eval(e.Args[0], iotaVal)
	if err != nil {
		return typedValue{}, err
	}
	v.guess = v.guess || r.typeDiffers(ident.Name)
	return r.convert(v, typ)
}

// shadowed reports whether the package declares something of its own under a predeclared name
func (r *constResolver) shadowed(name string) bool {
	if _, ok := r.types[name]; ok {
		return true
	}
	_, ok := r.decls[name]
	return ok
}

// evalLen evaluates len of a string constant
func (r *constResolver) evalLen(e *ast.CallExpr, iotaVal int64) (typedValue, error) {
	if len(e.Args) != 1 {
		return typedValue{}, fmt.Errorf("len takes a single argument")
	}
	v, err := r.eval(e.Args[0], iotaVal)
	if err != nil {
		return typedValue{}, err
	}
	if v.value.Kind() != constant.String {
		return typedValue{}, fmt.Errorf("len is only supported for a string constant")
	}
	return typedValue{value: constant.MakeInt64(int64(len(constant.StringVal(v.value)))), typ: "int", guess: v.guess}, nil
}

// evalMinMax evaluates the min and max builtins over constant arguments
func (r *constResolver) evalMinMax(e *ast.CallExpr, name string, iotaVal int64) (typedValue, error) {
	if len(e.Args) == 0 {
		return typedValue{}, fmt.Errorf("%s takes at least one argument", name)
	}
	op := token.LSS
	if name == "max" {
		op = token.GTR
	}

	var best typedValue
	typ, anyFloat, guess := "", false, false
	for i, arg := range e.Args {
		v, err := r.eval(arg, iotaVal)
		if err != nil {
			return typedValue{}, err
		}
		if err := requireNumeric(v.value); err != nil {
			return typedValue{}, err
		}
		typ = operandType(typ, v.typ) // a typed argument gives the result its type
		anyFloat = anyFloat || v.value.Kind() == constant.Float
		guess = guess || v.guess
		if i == 0 || constant.Compare(v.value, op, best.value) {
			best = v
		}
	}
	best.typ, best.guess = typ, guess
	if typ != "" && typ != unknownType {
		return r.convert(best, typ)
	}
	if anyFloat {
		// an untyped float argument makes the result untyped float, whichever argument won
		best.value = constant.ToFloat(best.value)
	}
	return best, nil
}

// roundFloat drops the precision a float type cannot hold, the compiler stores a typed float
// constant at the width of its type
func roundFloat(v constant.Value, typ string) constant.Value {
	if typ == "float32" {
		f, _ := constant.Float32Val(v)
		return constant.MakeFloat64(float64(f))
	}
	f, _ := constant.Float64Val(v)
	return constant.MakeFloat64(f)
}

// convert gives a value the named builtin type, reporting the values it cannot hold
func (r *constResolver) convert(v typedValue, typ string) (typedValue, error) {
	if typ == "string" {
		if v.value.Kind() == constant.Int {
			// converting a number to a string gives the utf-8 encoding of that code point
			n, ok := constant.Int64Val(v.value)
			if !ok || n < 0 || n > utf8.MaxRune {
				n = utf8.RuneError
			}
			return typedValue{value: constant.MakeString(string(rune(n))), typ: typ, guess: v.guess}, nil
		}
		if v.value.Kind() != constant.String {
			return typedValue{}, fmt.Errorf("value %s is not a string", v.value.String())
		}
		return typedValue{value: v.value, typ: typ, guess: v.guess}, nil
	}
	if floatTypes[typ] {
		f := constant.ToFloat(v.value)
		if f.Kind() == constant.Unknown {
			return typedValue{}, fmt.Errorf("value %s is not a number", v.value.String())
		}
		return typedValue{value: roundFloat(f, typ), typ: typ, guess: v.guess}, nil
	}
	iv, err := toInt(v.value)
	if err != nil {
		return typedValue{}, err
	}
	if err := checkIntRange(iv, typ); err != nil {
		return typedValue{}, err
	}
	return typedValue{value: iv, typ: typ, guess: v.guess}, nil
}

// literalValue converts an integer, float, string or character literal, covering every base and digit
// separator the language allows
func literalValue(lit *ast.BasicLit) (constant.Value, error) {
	switch lit.Kind {
	case token.INT, token.FLOAT, token.STRING:
		v := constant.MakeFromLiteral(lit.Value, lit.Kind, 0)
		if v.Kind() == constant.Unknown {
			return nil, fmt.Errorf("invalid literal %s", lit.Value)
		}
		return v, nil
	case token.CHAR:
		// go/constant ignores anything after the first character of a rune literal, unquote it here
		// instead so a literal holding more than one character is rejected
		if len(lit.Value) < 3 || lit.Value[0] != '\'' {
			return nil, fmt.Errorf("invalid literal %s", lit.Value)
		}
		r, _, tail, err := strconv.UnquoteChar(lit.Value[1:], '\'')
		if err != nil || tail != "'" {
			return nil, fmt.Errorf("invalid literal %s", lit.Value)
		}
		return constant.MakeInt64(int64(r)), nil
	}
	return nil, fmt.Errorf("literal %s is not a number", lit.Value)
}

// requireNumeric rejects values arithmetic is not defined for, go/constant panics on operands of
// mismatched kinds so everything is checked before it reaches an operator
func requireNumeric(v constant.Value) error {
	switch v.Kind() {
	case constant.Int, constant.Float:
		return nil
	}
	return fmt.Errorf("value %s is not a number", v.String())
}

// toInt converts a value to an integer, a fractional or non numeric value has no integer form
func toInt(v constant.Value) (constant.Value, error) {
	iv := constant.ToInt(v)
	if iv.Kind() != constant.Int {
		return nil, fmt.Errorf("value %s is not an integer", v.String())
	}
	return iv, nil
}

// checkIntRange reports whether a value fits the given integer type. an out of range value would
// produce generated code that does not compile. unknown type names are left alone.
func checkIntRange(v constant.Value, typ string) error {
	if typ == "" {
		typ = "int" // the template falls back to int when the type has no explicit underlying type
	}
	info, ok := intTypes[typ]
	if !ok {
		return nil
	}

	if !info.signed {
		if constant.Sign(v) < 0 {
			return fmt.Errorf("value %s is negative but the type is %s", v.ExactString(), typ)
		}
		n, exact := constant.Uint64Val(v)
		if !exact || (info.bits < 64 && n >= uint64(1)<<info.bits) {
			return fmt.Errorf("value %s overflows %s", v.ExactString(), typ)
		}
		return nil
	}

	n, exact := constant.Int64Val(v)
	if !exact {
		return fmt.Errorf("value %s overflows %s", v.ExactString(), typ)
	}
	if info.bits < 64 && (n < -1<<(info.bits-1) || n > 1<<(info.bits-1)-1) {
		return fmt.Errorf("value %s overflows %s", v.ExactString(), typ)
	}
	return nil
}
