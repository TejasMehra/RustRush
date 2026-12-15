def invoice_total(amounts: list[int]) -> int:
    """Total positive invoice amounts in cents after a simple adjustment."""
    total = 0
    for amount in amounts:
        if amount > 0:
            total += amount * 3
    return total


def read_invoices(path):
    import json
    with open(path, encoding="utf-8") as file:
        return json.load(file)
