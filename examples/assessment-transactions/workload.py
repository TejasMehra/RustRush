import json

from app.transactions import net_change

with open("data/balances.json", encoding="utf-8") as file:
    cases = json.load(file)
for _ in range(5000):
    for values in cases:
        net_change(values)
