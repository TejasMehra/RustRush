import unittest

from assessment_python_helper import Unsupported, translate


class TranslationTests(unittest.TestCase):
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

    def test_profiled_line_must_match_top_level_function(self):
        source = "class C:\n    def f(self): return 1\n\ndef f(values: list[int]) -> int:\n    return 0\n"
        with self.assertRaises(Unsupported):
            translate(source, "f", 2)
        self.assertIn("Ok(0_i64)", translate(source, "f", 4))


if __name__ == "__main__":
    unittest.main()
