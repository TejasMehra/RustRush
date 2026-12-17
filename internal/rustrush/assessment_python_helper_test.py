import json
import pathlib
import subprocess
import sys
import tempfile
import unittest

from assessment_python_helper import Unsupported, ai_source, ai_text_source, translate, translate_ai, translate_ai_text, translate_record_filter, translate_text_strip


class TranslationTests(unittest.TestCase):
    def test_ai_text_extraction_and_restrictions(self):
        source = '''def normalize(text: "private annotation") -> str:
    """private documentation"""
    # private comment
    return text.strip()
'''
        extracted = ai_text_source(source, "normalize", 1)
        self.assertNotIn("private", extracted)
        self.assertIn("return text.strip()", extracted)
        self.assertIn("trim_matches", translate_ai_text("def candidate(text: str) -> str:\n    return text.strip()\n"))
        for unsafe in [
            "def candidate(text):\n    return text.strip('x')\n",
            "def candidate(text):\n    return text.lower()\n",
            "def candidate(text: __import__('os')):\n    return text.strip()\n",
            "def candidate(text):\n    return text.strip()\nimport os\n",
        ]:
            with self.subTest(unsafe=unsafe):
                with self.assertRaises(Unsupported):
                    translate_ai_text(unsafe)
        with self.assertRaises(Unsupported):
            ai_text_source("def normalize(text):\n    return text.strip('private')\n", "normalize", 1)

    def test_text_normalization_translation_and_rejection(self):
        rust, chars = translate_text_strip("def f(text):\n    return text.strip('é雪')\n", "f", 1)
        self.assertEqual(chars, "é雪")
        self.assertIn("trim_matches", rust)
        self.assertIn("'\\u{e9}'", rust)
        for expression in ["text.lower()", "text.strip(chars)", "text.strip().lower()", "text.strip('x', 'y')"]:
            with self.subTest(expression=expression):
                with self.assertRaises(Unsupported):
                    translate_text_strip("def f(text):\n    return " + expression, "f", 1)

    def test_unsupported_record_filter_explains_both_domains(self):
        with tempfile.TemporaryDirectory() as directory:
            path = pathlib.Path(directory) / "app.py"
            path.write_text('def f(records):\n    return [r for r in records if r.get("status", "unknown") == "ok"]\n', encoding="utf-8")
            result = subprocess.run(
                [sys.executable, "-B", str(pathlib.Path(__file__).with_name("assessment_python_helper.py")),
                 "translate", str(path), "f", "1"],
                check=True, capture_output=True, text=True,
            )
        self.assertIn("record filter: record filtering requires", json.loads(result.stdout)["unsupported"])

    def test_record_filter_translation_and_rejection(self):
        source = """def settled(records: list[dict]) -> list[dict]:
    return [record for record in records if record["status"] == "settled"]
"""
        rust, key, value, missing_ok, guard, not_equal, mode = translate_record_filter(source, "settled", 1)
        self.assertEqual((key, value), ("status", "settled"))
        self.assertFalse(missing_ok)
        self.assertFalse(not_equal)
        self.assertEqual(mode, "filter")
        self.assertIsNone(guard)
        self.assertIn("== Some(&[115, 101, 116, 116, 108, 101, 100][..])", rust)
        guarded = 'def f(records):\n    return [r for r in records if "event" in r and r.get("status") == "completed"]\n'
        rust, key, value, missing_ok, guard, not_equal, mode = translate_record_filter(guarded, "f", 1)
        self.assertEqual((key, value, missing_ok, guard, not_equal), ("status", "completed", True, "event", False))
        self.assertIn("record.guard &&", rust)
        validation = 'def f(records):\n    return any(r.get("status") == "pending" for r in records)\n'
        rust, _, _, _, _, _, mode = translate_record_filter(validation, "f", 1)
        self.assertEqual(mode, "any")
        self.assertIn(".any(|record|", rust)
        validation = 'def f(records):\n    return all(r["status"] != "pending" for r in records)\n'
        rust, _, _, _, _, _, mode = translate_record_filter(validation, "f", 1)
        self.assertEqual(mode, "all")
        self.assertIn(".all(|record|", rust)
        for expression in [
            'sum(r.get("status") == "pending" for r in records)',
            'sum(1 for r in records if r.get("status") == "pending")',
        ]:
            rust, _, _, _, _, _, mode = translate_record_filter("def f(records):\n    return " + expression, "f", 1)
            self.assertEqual(mode, "sum")
            self.assertIn(".count()", rust)
        rust, key, _, missing_ok, guard, _, mode = translate_record_filter(
            'def f(records):\n    return sum(r["amount"] for r in records)\n', "f", 1)
        self.assertEqual((key, missing_ok, guard, mode), ("amount", False, None, "sum_amount"))
        self.assertIn("as i128", rust)
        for expression in [
            '[dict(record) for record in records if record["status"] == "settled"]',
            '[record for record in records if record.get("status", "settled") == "settled"]',
            '[record for record in records if record["status"] == 1]',
            '[record for record in records if record["status"] == "settled" if record["active"]]',
            'any(r["status"] == "settled" for r in records if r["active"])',
            'sum(2 for r in records if r["status"] == "settled")',
            'sum(r["status"] == "settled" for r in records if r["active"])',
            'sum(r["amount"] for r in records if r["active"])',
        ]:
            with self.subTest(expression=expression):
                with self.assertRaises(Unsupported):
                    translate_record_filter("def settled(records):\n    return " + expression, "settled", 1)

    def test_list_aggregation_is_derived_from_source(self):
        source = """
def invoice(values: list[int]) -> int:
    total = 0
    for value in values:
        if value > 0:
            total += value * 3
    return total
"""
        result = translate(source, "invoice")
        self.assertIn("checked_mul(3_i64)", result)
        self.assertIn("checked_add", result)
        self.assertIn("for &rr_value in values", result)

    def test_unsupported_semantics_are_rejected(self):
        bodies = [
            "return sum(values)",
            "total = 0\n    for value in values:\n        total += value // 2\n    return total",
            "return 9223372036854775808",
            "return unknown",
            "return -1 % 2",
            "return -1 / 2",
            "return len(other)",
            "len = 1\n    return len(values)",
            "values.append(1)\n    return 0",
            "λ = 1\n    return λ",
            "total = 0\n    for value in values:\n        for other in values:\n            total += other\n    return total",
        ]
        for body in bodies:
            with self.subTest(body=body):
                with self.assertRaises(Unsupported):
                    translate("def f(values: list[int]) -> int:\n    " + body + "\n", "f")

    def test_list_length_and_negative_index(self):
        source = """def f(values: list[int]) -> int:
    result = 0
    if len(values) > 0:
        result = values[-1]
    return result
"""
        result = translate(source, "f")
        self.assertIn("__rustrush_len(values)?", result)
        self.assertIn("__rustrush_index(values,", result)
        self.assertIn("values.get(index).copied()", result)

    def test_indexed_range_with_default_argument(self):
        source = """def f(values: List[int], gap: int = 1) -> int:
    count = 0
    for i in range(len(values) - gap):
        if values[i] < values[i + gap]:
            count += 1
    return count
"""
        result = translate(source, "f")
        self.assertIn("let mut rr_gap: i64 = 1_i64", result)
        self.assertIn("for rr_i in __rustrush_range(", result)
        self.assertIn("__rustrush_index(values,", result)

    def test_rejects_unsupported_defaults_and_range_loops(self):
        sources = [
            "def f(values: list[int], gap: int) -> int:\n    return gap\n",
            "def f(values: list[int], gap: int = True) -> int:\n    return gap\n",
            "def f(values: list[int], gap: int = -1) -> int:\n    return gap\n",
            "def f(values: list[int], gap: int = 1 + 1) -> int:\n    return gap\n",
            "def f(values: list[int], range: int = 1) -> int:\n    for i in range(1):\n        pass\n    return 0\n",
            "def f(values: list[int]) -> int:\n    range = 1\n    for i in range(1):\n        pass\n    return 0\n",
            "def f(values: list[int]) -> int:\n    for i in range(0, 1):\n        pass\n    return 0\n",
        ]
        for source in sources:
            with self.subTest(source=source):
                with self.assertRaises(Unsupported):
                    translate(source, "f")

    def test_profiled_line_must_match_top_level_function(self):
        source = "class C:\n    def f(self): return 1\n\ndef f(values: list[int]) -> int:\n    return 0\n"
        with self.assertRaises(Unsupported):
            translate(source, "f", 2)
        self.assertIn("Ok(0_i64)", translate(source, "f", 4))

    def test_ai_source_contains_only_selected_function_without_comments_or_docstring(self):
        source = '''SECRET = "not sent"
def f(values: list[int]) -> int:
    """not sent"""
    # not sent
    return sum(values)
'''
        result = ai_source(source, "f", 2)
        self.assertIn("return sum(values)", result)
        self.assertNotIn("not sent", result)
        self.assertNotIn("SECRET", result)

    def test_ai_source_rejects_embedded_strings_and_collections(self):
        for expression in ['int("secret")', "len([1, 2, 3])", "sum((1, 2))", "1.5", "api_key", "123456789",
                           "helper(values)", "external_value", "values.count(1)"]:
            with self.subTest(expression=expression):
                with self.assertRaises(Unsupported):
                    ai_source("def f(values: list[int]) -> int:\n    return " + expression, "f", 1)

    def test_ai_intermediate_cannot_inject_helpers_or_code(self):
        source = """def candidate(values: list[int]) -> int:
    total = 0
    for value in values:
        total += value
    return total
"""
        self.assertIn("for &rr_value in values", translate_ai(source))
        for unsafe in [
            "import os\n" + source,
            source + "\ndef helper():\n    return 0\n",
            "def candidate(values: list[int]) -> int:\n    return __import__('os').system('x')\n",
        ]:
            with self.subTest(unsafe=unsafe):
                with self.assertRaises(Unsupported):
                    translate_ai(unsafe)


if __name__ == "__main__":
    unittest.main()
