package rustrush

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/js"
)

func looksLikeJavaScriptRecords(fixture string) bool {
	data, err := os.ReadFile(fixture)
	if err != nil || len(data) > 16<<10 {
		return false
	}
	var rows []json.RawMessage
	if json.Unmarshal(data, &rows) != nil {
		return false
	}
	for _, row := range rows {
		row = bytes.TrimSpace(row)
		if len(row) == 0 {
			continue
		}
		if row[0] == '{' {
			return true
		}
		if row[0] == '[' {
			var values []json.RawMessage
			if json.Unmarshal(row, &values) == nil {
				for _, value := range values {
					value = bytes.TrimSpace(value)
					if len(value) > 0 && value[0] == '{' {
						return true
					}
				}
			}
		}
	}
	return false
}

type javascriptRecordFilter struct {
	key, value string
	notEqual   bool
	rust       string
}

func (filter javascriptRecordFilter) input(fixture string) (assessmentInput, error) {
	input, err := assessmentRecordInput(fixture, filter.key, filter.value, true, nil, filter.notEqual, "js_filter")
	input.batch = min(input.batch, 100_000)
	return input, err
}

func javascriptProperty(expr js.IExpr) string {
	switch node := expr.(type) {
	case *js.Var:
		return string(node.Name())
	case *js.LiteralExpr:
		return string(node.Data)
	case js.LiteralExpr:
		return string(node.Data)
	default:
		return ""
	}
}

func translateJavaScriptRecordFilter(source, name string) (javascriptRecordFilter, error) {
	tree, err := js.Parse(parse.NewInputString(source), js.Options{})
	if err != nil || len(tree.List) != 1 {
		return javascriptRecordFilter{}, fmt.Errorf("requires a single named function declaration")
	}
	fn, ok := tree.List[0].(*js.FuncDecl)
	if !ok || fn.Async || fn.Generator || fn.Name == nil || string(fn.Name.Name()) != name ||
		len(fn.Params.List) != 1 || fn.Params.Rest != nil || fn.Params.List[0].Default != nil || len(fn.Body.List) != 1 {
		return javascriptRecordFilter{}, fmt.Errorf("requires a synchronous function with one argument and a single return")
	}
	input, ok := fn.Params.List[0].Binding.(*js.Var)
	if !ok {
		return javascriptRecordFilter{}, fmt.Errorf("requires a named record-array argument")
	}
	ret, ok := fn.Body.List[0].(*js.ReturnStmt)
	if !ok {
		return javascriptRecordFilter{}, fmt.Errorf("requires returning an array filter")
	}
	call, ok := ret.Value.(*js.CallExpr)
	if !ok || call.Optional || len(call.Args.List) != 1 || call.Args.List[0].Rest {
		return javascriptRecordFilter{}, fmt.Errorf("requires one filter callback")
	}
	method, ok := call.X.(*js.DotExpr)
	if !ok || method.Optional || javascriptProperty(method.Y) != "filter" {
		return javascriptRecordFilter{}, fmt.Errorf("requires input.filter")
	}
	array, ok := method.X.(*js.Var)
	if !ok || string(array.Name()) != string(input.Name()) {
		return javascriptRecordFilter{}, fmt.Errorf("filter must operate on the input array")
	}
	arrow, ok := call.Args.List[0].Value.(*js.ArrowFunc)
	if !ok || arrow.Async || len(arrow.Params.List) != 1 || arrow.Params.Rest != nil ||
		arrow.Params.List[0].Default != nil || len(arrow.Body.List) != 1 {
		return javascriptRecordFilter{}, fmt.Errorf("filter requires a single-argument synchronous arrow callback")
	}
	record, ok := arrow.Params.List[0].Binding.(*js.Var)
	if !ok {
		return javascriptRecordFilter{}, fmt.Errorf("filter callback requires a named record")
	}
	result, ok := arrow.Body.List[0].(*js.ReturnStmt)
	if !ok {
		return javascriptRecordFilter{}, fmt.Errorf("filter callback requires a single return")
	}
	comparison, ok := result.Value.(*js.BinaryExpr)
	if !ok || comparison.Op != js.EqEqEqToken && comparison.Op != js.NotEqEqToken {
		return javascriptRecordFilter{}, fmt.Errorf("filter predicate requires strict string equality or inequality")
	}
	field, ok := comparison.X.(*js.DotExpr)
	if !ok || field.Optional {
		return javascriptRecordFilter{}, fmt.Errorf("filter predicate requires a record field")
	}
	owner, ok := field.X.(*js.Var)
	key := javascriptProperty(field.Y)
	if !ok || string(owner.Name()) != string(record.Name()) || !assessmentIdentifier.MatchString(key) {
		return javascriptRecordFilter{}, fmt.Errorf("filter predicate requires a named record field")
	}
	literal, ok := comparison.Y.(*js.LiteralExpr)
	if !ok || literal.TokenType != js.StringToken || len(literal.Data) < 2 {
		return javascriptRecordFilter{}, fmt.Errorf("filter predicate requires a string literal")
	}
	raw := string(literal.Data)
	if (raw[0] != '\'' && raw[0] != '"') || raw[len(raw)-1] != raw[0] || strings.Contains(raw[1:len(raw)-1], `\`) ||
		!utf8.ValidString(raw) || len(raw)-2 > 4096 || len(key) > 256 {
		return javascriptRecordFilter{}, fmt.Errorf("filter string literals must be valid unescaped UTF-8")
	}
	value := raw[1 : len(raw)-1]
	operator := "=="
	notEqual := comparison.Op == js.NotEqEqToken
	if notEqual {
		operator = "!="
	}
	literalBytes := make([]string, len(value))
	for i := 0; i < len(value); i++ {
		literalBytes[i] = fmt.Sprint(value[i])
	}
	rust := "fn candidate(values: &[Record]) -> Vec<&Record> {\n" +
		"    values.iter().filter(|record| record.field.as_deref() " + operator +
		" Some(&[" + strings.Join(literalBytes, ", ") + "][..])).collect()\n}\n"
	return javascriptRecordFilter{key: key, value: value, notEqual: notEqual, rust: rust}, nil
}
