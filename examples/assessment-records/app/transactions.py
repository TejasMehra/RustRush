def settled_transactions(transactions: list[dict]) -> list[dict]:
    return [transaction for transaction in transactions if transaction["status"] == "settled"]


def pending_transaction_count(transactions: list[dict]) -> int:
    return sum(1 for transaction in transactions if transaction.get("status") == "pending")


def total_amount_cents(transactions: list[dict]) -> int:
    return sum(transaction["amount_cents"] for transaction in transactions)
