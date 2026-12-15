from app.invoices import invoice_total, read_invoices


def main():
    amounts = read_invoices("data/amounts.json")
    result = 0
    for _ in range(5000):
        result = invoice_total(amounts)
    print(result)


if __name__ == "__main__":
    main()
