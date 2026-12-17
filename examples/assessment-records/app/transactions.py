def settled_transactions(transactions: list[dict]) -> list[dict]:
    return [transaction for transaction in transactions if transaction["status"] == "settled"]
