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


def main():
    mode = sys.argv[1]
    if mode == "profile":
        profile(sys.argv[2])
    elif mode == "translate":
        try:
            with open(sys.argv[2], encoding="utf-8") as file:
                source = file.read()
            rust, default = translate_details(source, sys.argv[3], int(sys.argv[4]))
            print(json.dumps({"source": rust, "default": default}))
        except (Unsupported, SyntaxError, UnicodeError) as error:
            print(json.dumps({"unsupported": str(error)}))
    else:
        raise ValueError("unknown helper mode")


if __name__ == "__main__":
    main()
