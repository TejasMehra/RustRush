import json

from app.transactions import pending_transaction_count, settled_transactions, total_amount_cents

with open("data/amounts.json", encoding="utf-8") as file:
    transactions = json.load(file)

for _ in range(5000):
    settled_transactions(transactions)
    pending_transaction_count(transactions)
    total_amount_cents(transactions)
