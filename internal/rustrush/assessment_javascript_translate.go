package rustrush

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/js"
)

type javascriptAssessmentTranslator struct {
	argument  string
	locals    map[string]bool
	constants map[string]bool
	loop      string
	index     string
}

func translateJavaScriptAssessment(source, name string) (string, error) {
	tree, err := js.Parse(parse.NewInputString(source), js.Options{})
	if err != nil {
		return "", fmt.Errorf("parse JavaScript function: %w", err)
	}
	if len(tree.List) != 1 {
		return "", fmt.Errorf("requires a single named function declaration")
	}
	fn, ok := tree.List[0].(*js.FuncDecl)
	if !ok || fn.Async || fn.Generator || fn.Name == nil || string(fn.Name.Name()) != name ||
		len(fn.Params.List) != 1 || fn.Params.Rest != nil || fn.Params.List[0].Default != nil {
		return "", fmt.Errorf("requires a named synchronous function with one array argument")
	}
	arg, ok := fn.Params.List[0].Binding.(*js.Var)
	if !ok || !assessmentIdentifier.Match(arg.Name()) {
		return "", fmt.Errorf("unsupported array argument")
	}
	body := fn.Body.List
	if len(body) == 0 {
		return "", fmt.Errorf("requires a final return")
	}
	ret, ok := body[len(body)-1].(*js.ReturnStmt)
	if !ok || ret.Value == nil {
		return "", fmt.Errorf("requires a final integer return")
	}
	translator := javascriptAssessmentTranslator{argument: string(arg.Name()), locals: map[string]bool{}, constants: map[string]bool{}}
	statements, err := translator.statements(body[:len(body)-1], true)
	if err != nil {
		return "", err
	}
	result, err := translator.integer(ret.Value)
	if err != nil {
		return "", err
	}
	return javascriptSafeArithmetic + "fn candidate(values: &[i64]) -> Result<i64, &'static str> {\n" +
		statements + "    Ok(" + result + ")\n}\n", nil
}

func (t *javascriptAssessmentTranslator) integer(expr js.IExpr) (string, error) {
	switch node := expr.(type) {
	case *js.GroupExpr:
		return t.integer(node.X)
	case *js.Var:
		name := string(node.Name())
		if t.locals[name] || name == t.loop {
			return "rr_" + name, nil
		}
	case *js.IndexExpr:
		array, arrayOK := node.X.(*js.Var)
		index, indexOK := node.Y.(*js.Var)
		if !node.Optional && arrayOK && indexOK && t.index != "" &&
			string(array.Name()) == t.argument && string(index.Name()) == t.index {
			return "rr_" + t.index, nil
		}
	case *js.LiteralExpr:
		if node.TokenType != js.IntegerToken {
			break
		}
		value, err := strconv.ParseInt(string(node.Data), 10, 64)
		if err != nil || value > 9_007_199_254_740_991 || len(node.Data) > 1 && node.Data[0] == '0' {
			return "", fmt.Errorf("integer literals must be decimal safe integers")
		}
		return strconv.FormatInt(value, 10) + "_i64", nil
	case *js.UnaryExpr:
		if node.Op == js.PosToken {
			return t.integer(node.X)
		}
		if node.Op == js.NegToken {
			value, err := t.integer(node.X)
			if err != nil {
				return "", err
			}
			return "__rustrush_sub(0, " + value + ")?", nil
		}
	case *js.BinaryExpr:
		operation := map[js.TokenType]string{js.AddToken: "__rustrush_add", js.SubToken: "__rustrush_sub", js.MulToken: "__rustrush_mul"}[node.Op]
		if operation != "" {
			left, err := t.integer(node.X)
			if err != nil {
				return "", err
			}
			right, err := t.integer(node.Y)
			if err != nil {
				return "", err
			}
			return operation + "(" + left + ", " + right + ")?", nil
		}
	}
	return "", fmt.Errorf("unsupported JavaScript integer expression")
}

func (t *javascriptAssessmentTranslator) condition(expr js.IExpr) (string, error) {
	if group, ok := expr.(*js.GroupExpr); ok {
		return t.condition(group.X)
	}
	if _, ok := expr.(*js.Var); ok {
		value, err := t.integer(expr)
		if err != nil {
			return "", err
		}
		return "(" + value + " != 0)", nil
	}
	node, ok := expr.(*js.BinaryExpr)
	if !ok {
		return "", fmt.Errorf("only integer comparisons are supported")
	}
	op := map[js.TokenType]string{
		js.EqEqEqToken: "==", js.NotEqEqToken: "!=", js.LtToken: "<",
		js.LtEqToken: "<=", js.GtToken: ">", js.GtEqToken: ">=",
	}[node.Op]
	if op == "" {
		return "", fmt.Errorf("only strict equality and integer comparisons are supported")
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

func (t *javascriptAssessmentTranslator) statements(nodes []js.IStmt, top bool) (string, error) {
	var out strings.Builder
	for _, statement := range nodes {
		switch node := statement.(type) {
		case *js.VarDecl:
			if !top || node.TokenType != js.LetToken || len(node.List) != 1 {
				return "", fmt.Errorf("only top-level let integer locals are supported")
			}
			binding, ok := node.List[0].Binding.(*js.Var)
			if !ok || node.List[0].Default == nil {
				return "", fmt.Errorf("local variables require an integer initializer")
			}
			name := string(binding.Name())
			if !assessmentIdentifier.MatchString(name) || name == t.argument || t.locals[name] {
				return "", fmt.Errorf("unsupported or shadowed local variable")
			}
			value, err := t.integer(node.List[0].Default)
			if err != nil {
				return "", err
			}
			t.locals[name] = true
			fmt.Fprintf(&out, "    let mut rr_%s: i64 = %s;\n", name, value)
		case *js.ExprStmt:
			assignment, ok := node.Value.(*js.BinaryExpr)
			if !ok {
				return "", fmt.Errorf("only local assignments are supported")
			}
			variable, ok := assignment.X.(*js.Var)
			if !ok || !t.locals[string(variable.Name())] || t.constants[string(variable.Name())] {
				return "", fmt.Errorf("assignment requires an existing local")
			}
			name := string(variable.Name())
			value, err := t.integer(assignment.Y)
			if err != nil {
				return "", err
			}
			switch assignment.Op {
			case js.EqToken:
				fmt.Fprintf(&out, "    rr_%s = %s;\n", name, value)
			case js.AddEqToken, js.SubEqToken, js.MulEqToken:
				op := map[js.TokenType]string{js.AddEqToken: "__rustrush_add", js.SubEqToken: "__rustrush_sub", js.MulEqToken: "__rustrush_mul"}[assignment.Op]
				fmt.Fprintf(&out, "    rr_%s = %s(rr_%s, %s)?;\n", name, op, name, value)
			default:
				return "", fmt.Errorf("unsupported assignment operator")
			}
		case *js.ForOfStmt:
			decl, ok := node.Init.(*js.VarDecl)
			array, arrayOK := node.Value.(*js.Var)
			if node.Await || t.loop != "" || t.index != "" || !ok || decl.TokenType != js.ConstToken || len(decl.List) != 1 ||
				!arrayOK || string(array.Name()) != t.argument || decl.List[0].Default != nil {
				return "", fmt.Errorf("only for (const value of input) loops are supported")
			}
			binding, ok := decl.List[0].Binding.(*js.Var)
			if !ok {
				return "", fmt.Errorf("unsupported loop binding")
			}
			name := string(binding.Name())
			if !assessmentIdentifier.MatchString(name) || name == t.argument || t.locals[name] {
				return "", fmt.Errorf("unsupported or shadowed loop variable")
			}
			t.loop = name
			body, err := t.statements(node.Body.List, false)
			t.loop = ""
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&out, "    for &rr_%s in values {\n%s    }\n", name, body)
		case *js.ForStmt:
			decl, declOK := node.Init.(*js.VarDecl)
			condition, conditionOK := node.Cond.(*js.BinaryExpr)
			post, postOK := node.Post.(*js.UnaryExpr)
			if !declOK || decl.TokenType != js.LetToken || len(decl.List) != 2 ||
				!conditionOK || condition.Op != js.LtToken || !postOK ||
				(post.Op != js.PreIncrToken && post.Op != js.PostIncrToken) || t.index != "" || t.loop != "" {
				return "", fmt.Errorf("only zero-based indexed loops over the input are supported")
			}
			index, indexOK := decl.List[0].Binding.(*js.Var)
			zero, zeroOK := decl.List[0].Default.(*js.LiteralExpr)
			lengthName, lengthNameOK := decl.List[1].Binding.(*js.Var)
			length, lengthOK := decl.List[1].Default.(*js.DotExpr)
			condIndex, condIndexOK := condition.X.(*js.Var)
			condLength, condLengthOK := condition.Y.(*js.Var)
			postIndex, postIndexOK := post.X.(*js.Var)
			if !indexOK || !zeroOK || zero.TokenType != js.IntegerToken || string(zero.Data) != "0" ||
				!lengthNameOK || !lengthOK || length.Optional || !condIndexOK || !condLengthOK || !postIndexOK {
				return "", fmt.Errorf("only zero-based indexed loops over the input are supported")
			}
			indexName, limitName := string(index.Name()), string(lengthName.Name())
			array, arrayOK := length.X.(*js.Var)
			property, propertyOK := length.Y.(js.LiteralExpr)
			if !assessmentIdentifier.MatchString(indexName) || !assessmentIdentifier.MatchString(limitName) ||
				indexName == limitName || indexName == t.argument || limitName == t.argument ||
				t.locals[indexName] || t.locals[limitName] || !arrayOK || string(array.Name()) != t.argument ||
				!propertyOK || string(property.Data) != "length" ||
				string(condIndex.Name()) != indexName || string(condLength.Name()) != limitName ||
				string(postIndex.Name()) != indexName {
				return "", fmt.Errorf("only zero-based indexed loops over the input are supported")
			}
			t.index = indexName
			bodyNodes := node.Body.List
			prefix, localName := "", ""
			if len(bodyNodes) > 0 {
				if local, ok := bodyNodes[0].(*js.VarDecl); ok && local.TokenType == js.ConstToken && len(local.List) == 1 {
					binding, ok := local.List[0].Binding.(*js.Var)
					if !ok || local.List[0].Default == nil {
						return "", fmt.Errorf("unsupported indexed-loop constant")
					}
					localName = string(binding.Name())
					if !assessmentIdentifier.MatchString(localName) || localName == t.argument ||
						localName == indexName || localName == limitName || t.locals[localName] {
						return "", fmt.Errorf("unsupported or shadowed indexed-loop constant")
					}
					value, err := t.integer(local.List[0].Default)
					if err != nil {
						return "", err
					}
					t.locals[localName], t.constants[localName] = true, true
					prefix = fmt.Sprintf("    let rr_%s: i64 = %s;\n", localName, value)
					bodyNodes = bodyNodes[1:]
				}
			}
			body, err := t.statements(bodyNodes, false)
			delete(t.locals, localName)
			delete(t.constants, localName)
			t.index = ""
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&out, "    for &rr_%s in values {\n%s%s    }\n", indexName, prefix, body)
		case *js.IfStmt:
			condition, err := t.condition(node.Cond)
			if err != nil {
				return "", err
			}
			branch := func(statement js.IStmt) (string, error) {
				if block, ok := statement.(*js.BlockStmt); ok {
					return t.statements(block.List, false)
				}
				return t.statements([]js.IStmt{statement}, false)
			}
			body, err := branch(node.Body)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&out, "    if %s {\n%s    }", condition, body)
			if node.Else != nil {
				body, err := branch(node.Else)
				if err != nil {
					return "", err
				}
				fmt.Fprintf(&out, " else {\n%s    }", body)
			}
			out.WriteByte('\n')
		default:
			return "", fmt.Errorf("unsupported JavaScript statement %T", statement)
		}
	}
	return out.String(), nil
}

const javascriptSafeArithmetic = `
fn __rustrush_safe(value: Option<i64>) -> Result<i64, &'static str> {
    match value {
        Some(v) if (-9_007_199_254_740_991..=9_007_199_254_740_991).contains(&v) => Ok(v),
        _ => Err("unsafe integer"),
    }
}
fn __rustrush_add(a: i64, b: i64) -> Result<i64, &'static str> { __rustrush_safe(a.checked_add(b)) }
fn __rustrush_sub(a: i64, b: i64) -> Result<i64, &'static str> { __rustrush_safe(a.checked_sub(b)) }
fn __rustrush_mul(a: i64, b: i64) -> Result<i64, &'static str> { __rustrush_safe(a.checked_mul(b)) }
`
