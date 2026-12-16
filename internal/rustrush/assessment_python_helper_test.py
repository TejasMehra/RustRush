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


if __name__ == "__main__":
    unittest.main()
