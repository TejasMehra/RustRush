import argparse
import sys


LIMIT_PRICE = 1000000
LIMIT_QUANTITY = 10000


def parse_record(body):
    fields = body.split(",")
    names = ("id", "active", "unit_price_cents", "quantity")
    if len(fields) != len(names):
        raise ValueError("record must contain id, active, unit_price_cents, and quantity")
    values = []
    for index, field in enumerate(fields):
        pair = field.split(":", 1)
        if len(pair) != 2 or pair[0] != '"' + names[index] + '"':
            raise ValueError("record field {} is invalid".format(index + 1))
        values.append(pair[1])
    try:
        item_id = int(values[0])
        price = int(values[2])
        quantity = int(values[3])
    except ValueError:
        raise ValueError("id, unit_price_cents, and quantity must be integers")
    if str(item_id) != values[0] or str(price) != values[2] or str(quantity) != values[3]:
        raise ValueError("id, unit_price_cents, and quantity must use canonical decimal integers")
    if values[1] not in ("true", "false"):
        raise ValueError("active must be a boolean")
    if item_id <= 0 or item_id > 1000000000 or price < 0 or price > LIMIT_PRICE or quantity < 0 or quantity > LIMIT_QUANTITY:
        raise ValueError("record values are outside the supported range")
    return item_id, values[1] == "true", price, quantity


def parse_records(text):
    text = text.strip()
    prefix, suffix = '{"records":[', ']}'
    if not text.startswith(prefix) or not text.endswith(suffix):
        raise ValueError("input is not a records fixture")
    body = text[len(prefix):-len(suffix)]
    if not body:
        raise ValueError("records must not be empty")
    parts = body.split("},{")
    if len(parts) > 1000:
        raise ValueError("records must contain at most 1000 entries")
    records = []
    for index, part in enumerate(parts):
        if index == 0 and part.startswith("{"):
            part = part[1:]
        if index == len(parts) - 1 and part.endswith("}"):
            part = part[:-1]
        try:
            records.append(parse_record(part))
        except ValueError as error:
            raise ValueError("record {}: {}".format(index + 1, error))
    return records


def parse_request(text):
    text = text.strip()
    prefix, suffix = '{"request":{', '}}'
    if not text.startswith(prefix) or not text.endswith(suffix):
        raise ValueError("input is not an API request fixture")
    return parse_record(text[len(prefix):-len(suffix)])


def run(path, iterations):
    with open(path, "rb") as source:
        data = source.read()
    text = data.decode("ascii")
    output = ""
    if text.startswith('{"records":['):
        for _ in range(iterations):
            records = parse_records(text)
            active = 0
            units = 0
            gross = 0
            for _, is_active, price, quantity in records:
                if is_active:
                    active += 1
                    units += quantity
                    gross += price * quantity
            output = '{{"records":{},"active":{},"units":{},"gross_cents":{}}}'.format(
                len(records), active, units, gross
            )
    elif text.startswith('{"request":{'):
        for _ in range(iterations):
            item_id, accepted, price, quantity = parse_request(text)
            amount = price * quantity if accepted else 0
            output = '{{"id":{},"accepted":{},"amount_cents":{}}}'.format(
                item_id, str(accepted).lower(), amount
            )
    else:
        for index in range(iterations):
            if index > 0:
                with open(path, "rb") as source:
                    data = source.read()
            hash_value = 14695981039346656037
            for value in data:
                hash_value = ((hash_value ^ value) * 1099511628211) & 0xFFFFFFFFFFFFFFFF
            output = '{{"bytes":{},"fnv1a64":"{:016x}"}}'.format(len(data), hash_value)
    return output


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--input", required=True)
    parser.add_argument("--iterations", required=True, type=int)
    args = parser.parse_args()
    if args.iterations <= 0:
        parser.error("--iterations must be positive")
    try:
        print(run(args.input, args.iterations))
    except (OSError, UnicodeError, ValueError) as error:
        print(error, file=sys.stderr)
        raise SystemExit(1)


if __name__ == "__main__":
    main()
