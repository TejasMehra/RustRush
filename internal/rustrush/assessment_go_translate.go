package rustrush

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
)

type goAssessmentTranslator struct {
	argument string
	locals   map[string]bool
	loop     string
	index    string
}

func translateGoAssessment(source []byte, name string) (string, int, error) {
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, "source.go", source, 0)
	if err != nil {
		return "", 0, fmt.Errorf("parse Go source: %w", err)
	}
	var selected *ast.FuncDecl
	for _, decl := range file.Decls {
		if function, ok := decl.(*ast.FuncDecl); ok && function.Name.Name == name && function.Recv == nil {
			if selected != nil {
				return "", 0, fmt.Errorf("multiple functions named %s", name)
			}
			selected = function
		}
	}
	if selected == nil || selected.Body == nil || selected.Type.TypeParams != nil ||
		selected.Type.Params == nil || len(selected.Type.Params.List) != 1 ||
		selected.Type.Results == nil || len(selected.Type.Results.List) != 1 {
		return "", 0, fmt.Errorf("requires a top-level func(values []int64) int64")
	}
	param := selected.Type.Params.List[0]
	resultField := selected.Type.Results.List[0]
	slice, sliceOK := param.Type.(*ast.ArrayType)
	if len(param.Names) != 1 || !sliceOK || slice.Len != nil || !goAssessmentIdent(slice.Elt, "int64") ||
		len(resultField.Names) > 1 || !goAssessmentIdent(resultField.Type, "int64") {
		return "", 0, fmt.Errorf("requires a top-level func(values []int64) int64")
	}
	arg := param.Names[0].Name
	if !assessmentIdentifier.MatchString(arg) || arg == "_" || arg == "int64" {
		return "", 0, fmt.Errorf("unsupported argument name")
	}
	body := selected.Body.List
	if len(body) == 0 {
		return "", 0, fmt.Errorf("requires a final return")
	}
	last, ok := body[len(body)-1].(*ast.ReturnStmt)
	if !ok || len(last.Results) > 1 || (len(last.Results) == 0 && len(resultField.Names) != 1) {
		return "", 0, fmt.Errorf("requires a final return")
	}
	t := goAssessmentTranslator{argument: arg, locals: make(map[string]bool)}
	prefix := ""
	if len(resultField.Names) == 1 {
		name := resultField.Names[0].Name
		if !assessmentIdentifier.MatchString(name) || name == "_" || name == "int64" || name == arg {
			return "", 0, fmt.Errorf("unsupported result variable")
		}
		t.locals[name] = true
		prefix = fmt.Sprintf("    let mut rr_%s: i64 = 0;\n", name)
	}
	statements, err := t.statements(body[:len(body)-1], true)
	if err != nil {
		return "", 0, err
	}
	result := ""
	if len(last.Results) == 0 {
		result = "rr_" + resultField.Names[0].Name
	} else {
		result, err = t.integer(last.Results[0])
		if err != nil {
			return "", 0, err
		}
	}
	return "fn candidate(values: &[i64]) -> Result<i64, &'static str> {\n" + prefix + statements + "    Ok(" + result + ")\n}\n",
		set.Position(selected.Pos()).Line, nil
}

func goAssessmentIdent(expr ast.Expr, name string) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == name
}

func (t *goAssessmentTranslator) integer(expr ast.Expr) (string, error) {
	switch node := expr.(type) {
	case *ast.ParenExpr:
		return t.integer(node.X)
	case *ast.BasicLit:
		if node.Kind != token.INT {
			break
		}
		value, err := strconv.ParseInt(strings.ReplaceAll(node.Value, "_", ""), 0, 64)
		if err != nil {
			return "", fmt.Errorf("integer literal outside int64")
		}
		return strconv.FormatInt(value, 10) + "_i64", nil
	case *ast.Ident:
		if t.locals[node.Name] || node.Name == t.loop {
			return "rr_" + node.Name, nil
		}
	case *ast.IndexExpr:
		if t.index != "" && goAssessmentIdent(node.X, t.argument) && goAssessmentIdent(node.Index, t.index) {
			return "rr_" + t.index, nil
		}
	case *ast.UnaryExpr:
		if node.Op == token.SUB {
			value, err := t.integer(node.X)
			if err != nil {
				return "", err
			}
			return "(" + value + ").wrapping_neg()", nil
		}
	case *ast.BinaryExpr:
		methods := map[token.Token]string{token.ADD: "wrapping_add", token.SUB: "wrapping_sub", token.MUL: "wrapping_mul"}
		if method := methods[node.Op]; method != "" {
			left, err := t.integer(node.X)
			if err != nil {
				return "", err
			}
			right, err := t.integer(node.Y)
			if err != nil {
				return "", err
			}
			return "(" + left + ")." + method + "(" + right + ")", nil
		}
	}
	return "", fmt.Errorf("unsupported Go integer expression")
}

func (t *goAssessmentTranslator) condition(expr ast.Expr) (string, error) {
	node, ok := expr.(*ast.BinaryExpr)
	if !ok {
		return "", fmt.Errorf("only simple integer comparisons are supported")
	}
	operators := map[token.Token]string{token.EQL: "==", token.NEQ: "!=", token.LSS: "<", token.LEQ: "<=", token.GTR: ">", token.GEQ: ">="}
	op := operators[node.Op]
	if op == "" {
		return "", fmt.Errorf("only simple integer comparisons are supported")
	}
	left, err := t.integer(node.X)
	if err != nil {
		return "", err
	}
	right, err := t.integer(node.Y)
	if err != nil {
		return "", err
	}
	return "(" + left + " " + op + " " + right + ")", nil
}

func (t *goAssessmentTranslator) statements(nodes []ast.Stmt, top bool) (string, error) {
	var out strings.Builder
	for _, stmt := range nodes {
		switch node := stmt.(type) {
		case *ast.DeclStmt:
			decl, ok := node.Decl.(*ast.GenDecl)
			if !ok || !top || decl.Tok != token.VAR || len(decl.Specs) != 1 {
				return "", fmt.Errorf("only top-level local int64 declarations are supported")
			}
			spec, ok := decl.Specs[0].(*ast.ValueSpec)
			if !ok || len(spec.Names) != 1 || len(spec.Values) != 0 || !goAssessmentIdent(spec.Type, "int64") {
				return "", fmt.Errorf("local variables must be declared as var name int64")
			}
			name := spec.Names[0].Name
			if !assessmentIdentifier.MatchString(name) || name == "_" || name == "int64" || name == t.argument || t.locals[name] {
				return "", fmt.Errorf("unsupported local variable")
			}
			t.locals[name] = true
			fmt.Fprintf(&out, "    let mut rr_%s: i64 = 0;\n", name)
		case *ast.AssignStmt:
			if len(node.Lhs) != 1 || len(node.Rhs) != 1 {
				return "", fmt.Errorf("multiple assignment is unsupported")
			}
			name, ok := node.Lhs[0].(*ast.Ident)
			if !ok || !t.locals[name.Name] {
				return "", fmt.Errorf("assignment requires an existing local")
			}
			value, err := t.integer(node.Rhs[0])
			if err != nil {
				return "", err
			}
			switch node.Tok {
			case token.ASSIGN:
				fmt.Fprintf(&out, "    rr_%s = %s;\n", name.Name, value)
			case token.ADD_ASSIGN, token.SUB_ASSIGN, token.MUL_ASSIGN:
				method := map[token.Token]string{token.ADD_ASSIGN: "wrapping_add", token.SUB_ASSIGN: "wrapping_sub", token.MUL_ASSIGN: "wrapping_mul"}[node.Tok]
				fmt.Fprintf(&out, "    rr_%s = rr_%s.%s(%s);\n", name.Name, name.Name, method, value)
			default:
				return "", fmt.Errorf("unsupported assignment operator")
			}
		case *ast.RangeStmt:
			key, keyOK := node.Key.(*ast.Ident)
			value, valueOK := node.Value.(*ast.Ident)
			if t.loop != "" || t.index != "" || !goAssessmentIdent(node.X, t.argument) || node.Tok != token.DEFINE ||
				!keyOK || key.Name != "_" || !valueOK || !assessmentIdentifier.MatchString(value.Name) ||
				value.Name == "_" || value.Name == "int64" || value.Name == t.argument || t.locals[value.Name] {
				return "", fmt.Errorf("only a single for _, value := range input loop is supported")
			}
			t.loop = value.Name
			body, err := t.statements(node.Body.List, false)
			t.loop = ""
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&out, "    for &rr_%s in values {\n%s    }\n", value.Name, body)
		case *ast.ForStmt:
			init, initOK := node.Init.(*ast.AssignStmt)
			condition, conditionOK := node.Cond.(*ast.BinaryExpr)
			post, postOK := node.Post.(*ast.IncDecStmt)
			if !initOK || !conditionOK || !postOK || init.Tok != token.DEFINE ||
				len(init.Lhs) != 1 || len(init.Rhs) != 1 || condition.Op != token.LSS || post.Tok != token.INC {
				return "", fmt.Errorf("only a zero-based indexed loop over the input is supported")
			}
			index, indexOK := init.Lhs[0].(*ast.Ident)
			zero, zeroOK := init.Rhs[0].(*ast.BasicLit)
			length, lengthOK := condition.Y.(*ast.CallExpr)
			if !indexOK || !assessmentIdentifier.MatchString(index.Name) || index.Name == "_" ||
				index.Name == "int64" || index.Name == "len" || index.Name == t.argument ||
				t.locals[index.Name] || t.locals["len"] || t.argument == "len" || t.loop != "" || t.index != "" ||
				!zeroOK || zero.Kind != token.INT || zero.Value != "0" ||
				!goAssessmentIdent(condition.X, index.Name) || !lengthOK ||
				!goAssessmentIdent(length.Fun, "len") || len(length.Args) != 1 ||
				!goAssessmentIdent(length.Args[0], t.argument) || length.Ellipsis.IsValid() ||
				!goAssessmentIdent(post.X, index.Name) {
				return "", fmt.Errorf("only a zero-based indexed loop over the input is supported")
			}
			t.index = index.Name
			body, err := t.statements(node.Body.List, false)
			t.index = ""
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&out, "    for &rr_%s in values {\n%s    }\n", index.Name, body)
		case *ast.IfStmt:
			if node.Init != nil {
				return "", fmt.Errorf("if initializer is unsupported")
			}
			condition, err := t.condition(node.Cond)
			if err != nil {
				return "", err
			}
			body, err := t.statements(node.Body.List, false)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&out, "    if %s {\n%s    }", condition, body)
			if node.Else != nil {
				other, ok := node.Else.(*ast.BlockStmt)
				if !ok {
					return "", fmt.Errorf("else-if is unsupported")
				}
				body, err := t.statements(other.List, false)
				if err != nil {
					return "", err
				}
				fmt.Fprintf(&out, " else {\n%s    }", body)
			}
			out.WriteByte('\n')
		default:
			return "", fmt.Errorf("unsupported Go statement %T", stmt)
		}
	}
	return out.String(), nil
}
