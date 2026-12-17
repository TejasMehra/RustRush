import ast
import contextlib
import cProfile
import json
import os
import pstats
import re
import runpy
import sys
import time


def profile(script):
    root = "/rr/src"
    os.chdir(root)
    sys.path.insert(0, root)
    sys.argv = [script]
    profiler = cProfile.Profile()
    start = time.perf_counter()
    with open(os.devnull, "w") as sink, contextlib.redirect_stdout(sink), contextlib.redirect_stderr(sink):
        profiler.runcall(runpy.run_path, script, run_name="__main__")
    duration = time.perf_counter() - start
    functions = []
    for (filename, line, name), (_, calls, exclusive, cumulative, _) in pstats.Stats(profiler).stats.items():
        if not filename.startswith(root + "/") or not name.isidentifier():
            continue
        functions.append({
            "path": filename[len(root) + 1:],
            "line": line,
            "function": name,
            "calls": calls,
            "exclusive_seconds": exclusive,
            "cumulative_seconds": cumulative,
        })
    functions.sort(key=lambda f: (-f["exclusive_seconds"], f["path"], f["line"], f["function"]))
    print(json.dumps({"duration_seconds": duration, "functions": functions[:50]}))


class Unsupported(Exception):
    pass


class Translator:
    def __init__(self, function):
        self.locals = set()
        self.loop = None
        self.argument = function.args.args[0].arg
        self.shadows_len = self.shadows_builtin(function, "len")
        self.shadows_range = self.shadows_builtin(function, "range")
        self.uses_len = False
        self.uses_index = False
        self.uses_range = False

    @staticmethod
    def shadows_builtin(function, name):
        return any(arg.arg == name for arg in function.args.args) or any(
            isinstance(node, ast.Name) and node.id == name and isinstance(node.ctx, ast.Store)
            for node in ast.walk(function)
        )

    def name(self, value):
        if not re.fullmatch(r"[A-Za-z_][A-Za-z0-9_]*", value):
            raise Unsupported("only ASCII identifiers are supported")
        return "rr_" + value

    def integer(self, node):
        if isinstance(node, ast.Constant) and type(node.value) is int:
            if not -(2**63) <= node.value < 2**63:
                raise Unsupported("integer literal outside i64")
            return str(node.value) + "_i64"
        if isinstance(node, ast.Name):
            if node.id not in self.locals and node.id != self.loop:
                raise Unsupported("unknown or global variable")
            return self.name(node.id)
        if isinstance(node, ast.UnaryOp) and isinstance(node.op, ast.USub):
            return "(" + self.integer(node.operand) + ").checked_neg().ok_or(\"overflow\")?"
        if (isinstance(node, ast.Call) and isinstance(node.func, ast.Name) and node.func.id == "len" and
                len(node.args) == 1 and not node.keywords and isinstance(node.args[0], ast.Name) and
                node.args[0].id == self.argument):
            if self.shadows_len:
                raise Unsupported("locally shadowed len is unsupported")
            self.uses_len = True
            return "__rustrush_len(values)?"
        if (isinstance(node, ast.Subscript) and isinstance(node.value, ast.Name) and
                node.value.id == self.argument):
            self.uses_index = True
            return "__rustrush_index(values, " + self.integer(node.slice) + ")?"
        if isinstance(node, ast.BinOp):
            methods = {ast.Add: "checked_add", ast.Sub: "checked_sub", ast.Mult: "checked_mul"}
            method = methods.get(type(node.op))
            if method is None:
                raise Unsupported("only checked addition, subtraction and multiplication are supported")
            return "(" + self.integer(node.left) + ")." + method + "(" + self.integer(node.right) + ").ok_or(\"overflow\")?"
        raise Unsupported("unsupported integer expression")

    def condition(self, node):
        if isinstance(node, ast.Compare) and len(node.ops) == 1 and len(node.comparators) == 1:
            operators = {ast.Eq: "==", ast.NotEq: "!=", ast.Lt: "<", ast.LtE: "<=", ast.Gt: ">", ast.GtE: ">="}
            operator = operators.get(type(node.ops[0]))
            if operator:
                return "(" + self.integer(node.left) + " " + operator + " " + self.integer(node.comparators[0]) + ")"
        raise Unsupported("only simple integer comparisons are supported in conditions")

    def statements(self, nodes, top_level=False):
        lines = []
        for node in nodes:
            if isinstance(node, ast.Assign) and len(node.targets) == 1 and isinstance(node.targets[0], ast.Name):
                name = node.targets[0].id
                if name == self.argument or name == self.loop:
                    raise Unsupported("argument or loop-variable reassignment is unsupported")
                expression = self.integer(node.value)
                if name not in self.locals:
                    if not top_level:
                        raise Unsupported("new variables inside branches or loops are unsupported")
                    self.locals.add(name)
                    lines.append("let mut " + self.name(name) + ": i64 = " + expression + ";")
                else:
                    lines.append(self.name(name) + " = " + expression + ";")
            elif isinstance(node, ast.AugAssign) and isinstance(node.target, ast.Name):
                name = node.target.id
                methods = {ast.Add: "checked_add", ast.Sub: "checked_sub", ast.Mult: "checked_mul"}
                method = methods.get(type(node.op))
                if name not in self.locals or method is None:
                    raise Unsupported("unsupported augmented assignment")
                variable = self.name(name)
                lines.append(variable + " = " + variable + "." + method + "(" + self.integer(node.value) + ").ok_or(\"overflow\")?;")
            elif isinstance(node, ast.For) and isinstance(node.target, ast.Name) and isinstance(node.iter, ast.Name):
                if self.loop is not None or node.iter.id != self.argument or node.orelse:
                    raise Unsupported("only a single-level loop over the input list is supported")
                if node.target.id in self.locals or node.target.id == self.argument:
                    raise Unsupported("loop variable may not shadow another variable")
                self.loop = node.target.id
                body = self.statements(node.body)
                lines.append("for &" + self.name(self.loop) + " in values {")
                lines.extend(body)
                lines.append("}")
                self.loop = None
            elif (isinstance(node, ast.For) and isinstance(node.target, ast.Name) and
                  isinstance(node.iter, ast.Call) and isinstance(node.iter.func, ast.Name) and
                  node.iter.func.id == "range" and len(node.iter.args) == 1 and not node.iter.keywords):
                if self.loop is not None or node.orelse or self.shadows_range:
                    raise Unsupported("only an unshadowed single-level range loop is supported")
                if node.target.id in self.locals or node.target.id == self.argument:
                    raise Unsupported("loop variable may not shadow another variable")
                end = self.integer(node.iter.args[0])
                self.uses_range = True
                self.loop = node.target.id
                body = self.statements(node.body)
                lines.append("for " + self.name(self.loop) + " in __rustrush_range(" + end + ") {")
                lines.extend(body)
                lines.append("}")
                self.loop = None
            elif isinstance(node, ast.If):
                lines.append("if " + self.condition(node.test) + " {")
                lines.extend(self.statements(node.body))
                if node.orelse:
                    lines.append("} else {")
                    lines.extend(self.statements(node.orelse))
                lines.append("}")
            else:
                raise Unsupported("unsupported statement: " + type(node).__name__)
        return lines


def translate_details(source, name, line=None):
    tree = ast.parse(source)
    matches = [node for node in tree.body if isinstance(node, ast.FunctionDef) and node.name == name and
               (line is None or node.lineno == line)]
    if len(matches) != 1:
        raise Unsupported("select one top-level function")
    function = matches[0]
    args = function.args
    if (function.decorator_list or args.posonlyargs or len(args.args) not in (1, 2) or args.vararg or
            args.kwarg or args.kwonlyargs or len(args.defaults) != len(args.args) - 1 or function.returns is None):
        raise Unsupported("requires an annotated list argument and at most one defaulted integer argument")
    annotation = args.args[0].annotation
    if not (isinstance(annotation, ast.Subscript) and isinstance(annotation.value, ast.Name) and
            annotation.value.id in ("list", "List") and isinstance(annotation.slice, ast.Name) and
            annotation.slice.id == "int" and isinstance(function.returns, ast.Name) and
            function.returns.id == "int"):
        raise Unsupported("requires signature function(values: list[int]) -> int")
    default = None
    if len(args.args) == 2:
        value = args.defaults[0]
        if (not isinstance(args.args[1].annotation, ast.Name) or args.args[1].annotation.id != "int" or
                not isinstance(value, ast.Constant) or type(value.value) is not int or
                not 0 <= value.value < 2**63):
            raise Unsupported("the optional integer argument requires a nonnegative literal default")
        default = value.value
    body = function.body
    if body and isinstance(body[0], ast.Expr) and isinstance(body[0].value, ast.Constant) and isinstance(body[0].value.value, str):
        body = body[1:]
    if not body or not isinstance(body[-1], ast.Return) or body[-1].value is None:
        raise Unsupported("requires a final return expression")
    translator = Translator(function)
    if default is not None:
        translator.locals.add(args.args[1].arg)
    statements = translator.statements(body[:-1], top_level=True)
    result = translator.integer(body[-1].value)
    helpers = ""
    if translator.uses_len:
        helpers += """
fn __rustrush_len(values: &[i64]) -> Result<i64, &'static str> {
    i64::try_from(values.len()).map_err(|_| "length overflow")
}
"""
    if translator.uses_index:
        helpers += """
fn __rustrush_index(values: &[i64], index: i64) -> Result<i64, &'static str> {
    let length = i64::try_from(values.len()).map_err(|_| "length overflow")?;
    let index = if index < 0 { index.checked_add(length).ok_or("index overflow")? } else { index };
    let index = usize::try_from(index).map_err(|_| "index out of range")?;
    values.get(index).copied().ok_or("index out of range")
}
"""
    if translator.uses_range:
        helpers += """
fn __rustrush_range(end: i64) -> std::ops::Range<i64> {
    0_i64..end
}
"""
    prefix = ""
    if default is not None:
        prefix = "    let mut " + translator.name(args.args[1].arg) + ": i64 = " + str(default) + "_i64;\n"
    result_source = helpers + "fn candidate(values: &[i64]) -> Result<i64, &'static str> {\n" + prefix + "\n".join("    " + line for line in statements) + "\n    Ok(" + result + ")\n}\n"
    return result_source, default


def translate(source, name, line=None):
    return translate_details(source, name, line)[0]


def translate_text_strip(source, name, line):
    tree = ast.parse(source)
    matches = [node for node in tree.body if isinstance(node, ast.FunctionDef) and
               node.name == name and node.lineno == line]
    if len(matches) != 1:
        raise Unsupported("select one top-level function")
    function = matches[0]
    args = function.args
    if (function.decorator_list or args.posonlyargs or len(args.args) != 1 or args.defaults or
            args.vararg or args.kwarg or args.kwonlyargs):
        raise Unsupported("text normalization requires one positional argument and no decorators or defaults")
    body = function.body
    if body and isinstance(body[0], ast.Expr) and isinstance(body[0].value, ast.Constant) and type(body[0].value.value) is str:
        body = body[1:]
    if len(body) != 1 or not isinstance(body[0], ast.Return):
        raise Unsupported("text normalization requires a single return")
    call = body[0].value
    if (not isinstance(call, ast.Call) or not isinstance(call.func, ast.Attribute) or
            not isinstance(call.func.value, ast.Name) or call.func.value.id != args.args[0].arg or
            call.func.attr not in ("strip", "lstrip", "rstrip") or call.keywords or len(call.args) > 1):
        raise Unsupported("text normalization supports strip, lstrip or rstrip on the input string")
    if call.args:
        if not isinstance(call.args[0], ast.Constant) or type(call.args[0].value) is not str:
            raise Unsupported("strip characters must be a string literal")
        chars = call.args[0].value
        if len(chars.encode("utf-8")) > 256:
            raise Unsupported("strip characters exceed the supported size")
        pattern = " | ".join("'\\u{%x}'" % ord(char) for char in sorted(set(chars)))
        predicate = "matches!(c, " + pattern + ")" if pattern else "false"
    else:
        chars = None
        predicate = ("matches!(c as u32, 0x09..=0x0d | 0x1c..=0x20 | 0x85 | 0xa0 | "
                     "0x1680 | 0x2000..=0x200a | 0x2028..=0x2029 | 0x202f | 0x205f | 0x3000)")
    method = {"strip": "trim_matches", "lstrip": "trim_start_matches", "rstrip": "trim_end_matches"}[call.func.attr]
    return "fn candidate(value: &str) -> &str {\n    value." + method + "(|c: char| " + predicate + ")\n}\n", chars


def translate_record_filter(source, name, line):
    tree = ast.parse(source)
    matches = [node for node in tree.body if isinstance(node, ast.FunctionDef) and
               node.name == name and node.lineno == line]
    if len(matches) != 1:
        raise Unsupported("select one top-level function")
    function = matches[0]
    args = function.args
    if (function.decorator_list or args.posonlyargs or len(args.args) != 1 or args.defaults or
            args.vararg or args.kwarg or args.kwonlyargs):
        raise Unsupported("record filtering requires one positional argument and no decorators or defaults")
    body = function.body
    if body and isinstance(body[0], ast.Expr) and isinstance(body[0].value, ast.Constant) and isinstance(body[0].value.value, str):
        body = body[1:]
    if len(body) != 1 or not isinstance(body[0], ast.Return):
        raise Unsupported("record processing requires a single return")
    expression = body[0].value
    mode = "filter"
    if (isinstance(expression, ast.Call) and isinstance(expression.func, ast.Name) and
            expression.func.id in ("any", "all", "sum") and len(expression.args) == 1 and not expression.keywords and
            isinstance(expression.args[0], ast.GeneratorExp)):
        mode = expression.func.id
        if args.args[0].arg == mode:
            raise Unsupported("record validation cannot shadow the built-in " + mode)
        expression = expression.args[0]
    if not isinstance(expression, (ast.ListComp, ast.GeneratorExp)) or (
            mode == "filter" and not isinstance(expression, ast.ListComp)):
        raise Unsupported("record processing requires a filter or any/all/sum generator")
    if len(expression.generators) != 1:
        raise Unsupported("record processing requires one comprehension loop")
    loop = expression.generators[0]
    if (loop.is_async or not isinstance(loop.target, ast.Name) or
            not isinstance(loop.iter, ast.Name) or loop.iter.id != args.args[0].arg):
        raise Unsupported("record processing requires a loop over the input")
    if mode == "sum" and not loop.ifs and isinstance(expression.elt, ast.Subscript):
        field = expression.elt
        if (not isinstance(field.value, ast.Name) or field.value.id != loop.target.id or
                not isinstance(field.slice, ast.Constant) or type(field.slice.value) is not str):
            raise Unsupported("record amount aggregation requires record['key']")
        key = field.slice.value
        if len(key.encode("utf-8")) > 256:
            raise Unsupported("record key exceeds the supported size")
        rust = ("fn candidate(values: &[Record]) -> i128 {\n"
                "    values.iter().map(|record| record.amount as i128).sum()\n}\n")
        return rust, key, "", False, None, False, "sum_amount"
    if mode == "filter":
        if (not isinstance(expression.elt, ast.Name) or expression.elt.id != loop.target.id or
                len(loop.ifs) != 1):
            raise Unsupported("record filtering requires returning unchanged input records")
        condition = loop.ifs[0]
    elif mode == "sum" and len(loop.ifs) == 1:
        if not isinstance(expression.elt, ast.Constant) or type(expression.elt.value) is not int or expression.elt.value != 1:
            raise Unsupported("record counting requires sum(1 for ... if predicate)")
        condition = loop.ifs[0]
    else:
        if loop.ifs:
            raise Unsupported("record validation does not support generator filters")
        condition = expression.elt
    guard = None
    if isinstance(condition, ast.BoolOp) and isinstance(condition.op, ast.And) and len(condition.values) == 2:
        membership, condition = condition.values
        if (not isinstance(membership, ast.Compare) or len(membership.ops) != 1 or
                not isinstance(membership.ops[0], ast.In) or len(membership.comparators) != 1 or
                not isinstance(membership.left, ast.Constant) or type(membership.left.value) is not str or
                not isinstance(membership.comparators[0], ast.Name) or
                membership.comparators[0].id != loop.target.id):
            raise Unsupported("record filter guard must be 'key' in record")
        guard = membership.left.value
    if (not isinstance(condition, ast.Compare) or len(condition.ops) != 1 or
            not isinstance(condition.ops[0], (ast.Eq, ast.NotEq)) or len(condition.comparators) != 1 or
            not isinstance(condition.comparators[0], ast.Constant) or type(condition.comparators[0].value) is not str):
        raise Unsupported("record filtering requires a string equality or inequality")
    field = condition.left
    missing_ok = False
    if (isinstance(field, ast.Subscript) and isinstance(field.value, ast.Name) and
            field.value.id == loop.target.id and isinstance(field.slice, ast.Constant) and type(field.slice.value) is str):
        key = field.slice.value
    elif (isinstance(field, ast.Call) and isinstance(field.func, ast.Attribute) and field.func.attr == "get" and
          isinstance(field.func.value, ast.Name) and field.func.value.id == loop.target.id and
          len(field.args) == 1 and not field.keywords and isinstance(field.args[0], ast.Constant) and
          type(field.args[0].value) is str):
        key = field.args[0].value
        missing_ok = True
    else:
        raise Unsupported("record filtering requires record['key'] or record.get('key')")
    value = condition.comparators[0].value
    if (len(key.encode("utf-8")) > 256 or len(value.encode("utf-8")) > 4096 or
            guard is not None and len(guard.encode("utf-8")) > 256):
        raise Unsupported("record filter key or value exceeds the supported size")
    literal = ", ".join(str(byte) for byte in value.encode("utf-8"))
    not_equal = isinstance(condition.ops[0], ast.NotEq)
    operator = "!=" if not_equal else "=="
    prefix = "record.guard && " if guard is not None else ""
    predicate = prefix + "record.field.as_deref() " + operator + " Some(&[" + literal + "][..])"
    if mode == "filter":
        rust = ("fn candidate(values: &[Record]) -> Vec<&Record> {\n"
                "    values.iter().filter(|record| " + predicate + ").collect()\n}\n")
    elif mode == "sum":
        rust = ("fn candidate(values: &[Record]) -> usize {\n"
                "    values.iter().filter(|record| " + predicate + ").count()\n}\n")
    else:
        rust = ("fn candidate(values: &[Record]) -> bool {\n"
                "    values.iter()." + mode + "(|record| " + predicate + ")\n}\n")
    return rust, key, value, missing_ok, guard, not_equal, mode


def ai_source(source, name, line):
    tree = ast.parse(source)
    matches = [node for node in tree.body if isinstance(node, ast.FunctionDef) and
               node.name == name and node.lineno == line]
    if len(matches) != 1:
        raise Unsupported("select one top-level function")
    function = matches[0]
    args = function.args
    if (function.decorator_list or args.posonlyargs or len(args.args) != 1 or args.defaults or
            args.vararg or args.kwarg or args.kwonlyargs):
        raise Unsupported("AI generation requires one positional argument and no decorators or defaults")
    annotation = args.args[0].annotation
    if not (isinstance(annotation, ast.Subscript) and isinstance(annotation.value, ast.Name) and
            annotation.value.id in ("list", "List") and isinstance(annotation.slice, ast.Name) and
            annotation.slice.id == "int" and isinstance(function.returns, ast.Name) and
            function.returns.id == "int"):
        raise Unsupported("AI generation requires function(values: list[int]) -> int")
    if (function.body and isinstance(function.body[0], ast.Expr) and
            isinstance(function.body[0].value, ast.Constant) and
            isinstance(function.body[0].value.value, str)):
        function.body = function.body[1:]
    allowed_calls = {"sum", "min", "max", "abs", "range", "len", "enumerate"}
    locals_ = {args.args[0].arg} | {
        node.id for node in ast.walk(function) if isinstance(node, ast.Name) and isinstance(node.ctx, ast.Store)
    }
    for node in ast.walk(function):
        if ((isinstance(node, ast.FunctionDef) and node is not function) or
                isinstance(node, (ast.Lambda, ast.Attribute, ast.Global, ast.Nonlocal, ast.Import, ast.ImportFrom))):
            raise Unsupported("AI source cannot depend on helpers, imports, attributes, or globals")
        if isinstance(node, ast.Call) and (not isinstance(node.func, ast.Name) or node.func.id not in allowed_calls):
            raise Unsupported("AI source can call only supported built-ins")
        if isinstance(node, ast.Call) and isinstance(node.func, ast.Name) and node.func.id in locals_:
            raise Unsupported("AI source cannot call a locally shadowed built-in")
        if (isinstance(node, ast.Name) and isinstance(node.ctx, ast.Load) and
                node.id not in locals_ and node.id not in allowed_calls and node.id not in {"list", "List", "int"}):
            raise Unsupported("AI source cannot depend on global values")
        if isinstance(node, ast.Subscript) and isinstance(node.ctx, (ast.Store, ast.Del)):
            raise Unsupported("AI source cannot mutate the input")
    constants = [node.value for node in ast.walk(function) if isinstance(node, ast.Constant)]
    if any(type(value) not in (int, bool, type(None)) for value in constants):
        raise Unsupported("AI source contains unsupported literals; remove sensitive data before retrying")
    if any(isinstance(node, (ast.List, ast.Set, ast.Dict)) or
           isinstance(node, ast.Tuple) and isinstance(node.ctx, ast.Load) for node in ast.walk(function)):
        raise Unsupported("AI source contains literal collections; remove embedded data before retrying")
    if len(constants) > 32 or any(type(value) is int and abs(value) > 1_000_000 for value in constants):
        raise Unsupported("AI source contains too many or oversized numeric literals")
    sensitive_name = re.compile(r"(password|passwd|secret|credential|token|api_?key|private_?key|access_?key)", re.I)
    if any(sensitive_name.search(node.id if isinstance(node, ast.Name) else node.arg)
           for node in ast.walk(function) if isinstance(node, (ast.Name, ast.arg))):
        raise Unsupported("AI source contains a potentially sensitive identifier; review it before retrying")
    result = ast.unparse(function)
    if len(result.encode("utf-8")) > 64 << 10:
        raise Unsupported("AI source exceeds the transmission limit")
    return result


def ai_text_source(source, name, line):
    _, chars = translate_text_strip(source, name, line)
    if chars is not None:
        raise Unsupported("AI text generation does not transmit literal character sets")
    tree = ast.parse(source)
    function = next(node for node in tree.body if isinstance(node, ast.FunctionDef) and
                    node.name == name and node.lineno == line)
    if getattr(function, "type_params", []):
        raise Unsupported("AI text generation does not support generic type parameters")
    sensitive_name = re.compile(r"(password|passwd|secret|credential|token|api_?key|private_?key|access_?key)", re.I)
    if any(sensitive_name.search(node.id if isinstance(node, ast.Name) else node.arg)
           for node in ast.walk(function) if isinstance(node, (ast.Name, ast.arg))):
        raise Unsupported("AI source contains a potentially sensitive identifier; review it before retrying")
    function.args.args[0].annotation = None
    function.returns = None
    if len(function.body) > 1:
        function.body = function.body[1:]
    return ast.unparse(function)


def translate_ai(source):
    tree = ast.parse(source)
    if (len(tree.body) != 1 or not isinstance(tree.body[0], ast.FunctionDef) or
            tree.body[0].name != "candidate" or tree.body[0].decorator_list or
            len(tree.body[0].args.args) != 1 or tree.body[0].args.defaults):
        raise Unsupported("AI intermediate must contain only one candidate function")
    return translate(source, "candidate")


def translate_ai_text(source):
    tree = ast.parse(source)
    if len(tree.body) != 1 or not isinstance(tree.body[0], ast.FunctionDef) or tree.body[0].name != "candidate":
        raise Unsupported("AI intermediate must contain only one candidate function")
    function = tree.body[0]
    annotations = [function.returns] + [arg.annotation for arg in function.args.args]
    if (getattr(function, "type_params", []) or
            any(annotation is not None and not (isinstance(annotation, ast.Name) and annotation.id == "str")
                for annotation in annotations) or
            any(isinstance(node, ast.Constant) for node in ast.walk(function))):
        raise Unsupported("AI text intermediate cannot contain literals or unsupported annotations")
    rust, chars = translate_text_strip(source, "candidate", tree.body[0].lineno)
    if chars is not None:
        raise Unsupported("AI text intermediate cannot contain literal character sets")
    return rust


def main():
    mode = sys.argv[1]
    if mode == "profile":
        profile(sys.argv[2])
    elif mode == "translate":
        try:
            with open(sys.argv[2], encoding="utf-8") as file:
                source = file.read()
            try:
                rust, default = translate_details(source, sys.argv[3], int(sys.argv[4]))
                print(json.dumps({"source": rust, "default": default}))
            except Unsupported as integer_error:
                try:
                    rust, key, value, missing_ok, guard, not_equal, mode = translate_record_filter(source, sys.argv[3], int(sys.argv[4]))
                    print(json.dumps({"source": rust, "record_key": key, "record_value": value,
                                      "record_missing_ok": missing_ok, "record_guard": guard,
                                      "record_not_equal": not_equal, "record_mode": mode}))
                except Unsupported as record_error:
                    try:
                        rust, chars = translate_text_strip(source, sys.argv[3], int(sys.argv[4]))
                        print(json.dumps({"source": rust, "text_mode": True, "text_chars": chars}))
                    except Unsupported as text_error:
                        raise Unsupported(str(integer_error) + "; record filter: " + str(record_error) +
                                          "; text normalization: " + str(text_error))
        except (Unsupported, SyntaxError, UnicodeError) as error:
            print(json.dumps({"unsupported": str(error)}))
    elif mode == "ai-source":
        try:
            with open(sys.argv[2], encoding="utf-8") as file:
                source = file.read()
            try:
                selected = ai_source(source, sys.argv[3], int(sys.argv[4]))
                contract = "list[int]"
            except Unsupported as integer_error:
                try:
                    selected = ai_text_source(source, sys.argv[3], int(sys.argv[4]))
                    contract = "str"
                except Unsupported as text_error:
                    raise Unsupported(str(integer_error) + "; text: " + str(text_error))
            used = sorted({node.func.id for node in ast.walk(ast.parse(selected))
                           if isinstance(node, ast.Call) and isinstance(node.func, ast.Name)})
            print(json.dumps({"source": selected, "builtins": used, "input_type": contract}))
        except (Unsupported, SyntaxError, UnicodeError) as error:
            print(json.dumps({"unsupported": str(error)}))
    elif mode == "ai-translate":
        try:
            source = sys.stdin.read(64 * 1024 + 1)
            if len(source.encode("utf-8")) > 64 * 1024:
                raise Unsupported("AI intermediate exceeds the size limit")
            print(json.dumps({"source": translate_ai(source)}))
        except (Unsupported, SyntaxError, UnicodeError) as error:
            print(json.dumps({"unsupported": str(error)}))
    elif mode == "ai-translate-text":
        try:
            source = sys.stdin.read(64 * 1024 + 1)
            if len(source.encode("utf-8")) > 64 * 1024:
                raise Unsupported("AI intermediate exceeds the size limit")
            print(json.dumps({"source": translate_ai_text(source)}))
        except (Unsupported, SyntaxError, UnicodeError) as error:
            print(json.dumps({"unsupported": str(error)}))
    else:
        raise ValueError("unknown helper mode")


if __name__ == "__main__":
    main()
