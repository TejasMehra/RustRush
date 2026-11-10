use std::{env, fs, process};

const LIMIT_PRICE: i64 = 1_000_000;
const LIMIT_QUANTITY: i64 = 10_000;

#[derive(Clone, Copy)]
struct Record {
    id: i64,
    active: bool,
    price: i64,
    quantity: i64,
}

fn parse_record(body: &str) -> Result<Record, String> {
    let fields = body.split(',').collect::<Vec<_>>();
    let names = ["id", "active", "unit_price_cents", "quantity"];
    if fields.len() != names.len() {
        return Err("record must contain id, active, unit_price_cents, and quantity".into());
    }
    let mut values = Vec::with_capacity(fields.len());
    for (index, field) in fields.iter().enumerate() {
        let (key, value) = match field.split_once(':') {
            Some(parts) => parts,
            None => return Err(format!("record field {} is invalid", index + 1)),
        };
        if key != format!("\"{}\"", names[index]) {
            return Err(format!("record field {} is invalid", index + 1));
        }
        values.push(value);
    }
    let id = parse_integer(values[0]).ok_or("id must be an integer")?;
    let active = match values[1] {
        "true" => true,
        "false" => false,
        _ => return Err("active must be a boolean".into()),
    };
    let price = parse_integer(values[2]).ok_or("unit_price_cents must be an integer")?;
    let quantity = parse_integer(values[3]).ok_or("quantity must be an integer")?;
    if id <= 0 || id > 1_000_000_000 || price < 0 || price > LIMIT_PRICE || quantity < 0 || quantity > LIMIT_QUANTITY {
        return Err("record values are outside the supported range".into());
    }
    Ok(Record { id, active, price, quantity })
}

fn parse_integer(text: &str) -> Option<i64> {
    let value = text.parse::<i64>().ok()?;
    if value.to_string() == text { Some(value) } else { None }
}

fn parse_records(input: &str) -> Result<Vec<Record>, String> {
    let input = input.trim();
    const PREFIX: &str = "{\"records\":[";
    const SUFFIX: &str = "]}";
    if !input.starts_with(PREFIX) || !input.ends_with(SUFFIX) {
        return Err("input is not a records fixture".into());
    }
    let body = &input[PREFIX.len()..input.len() - SUFFIX.len()];
    if body.is_empty() {
        return Err("records must not be empty".into());
    }
    let parts = body.split("},{").collect::<Vec<_>>();
    if parts.len() > 1000 {
        return Err("records must contain at most 1000 entries".into());
    }
    let mut records = Vec::with_capacity(parts.len());
    for (index, original) in parts.iter().enumerate() {
        let mut part = *original;
        if index == 0 {
            part = part.strip_prefix('{').unwrap_or(part);
        }
        if index == parts.len() - 1 {
            part = part.strip_suffix('}').unwrap_or(part);
        }
        records.push(parse_record(part).map_err(|error| format!("record {}: {}", index + 1, error))?);
    }
    Ok(records)
}

fn parse_request(input: &str) -> Result<Record, String> {
    let input = input.trim();
    const PREFIX: &str = "{\"request\":{";
    const SUFFIX: &str = "}}";
    if !input.starts_with(PREFIX) || !input.ends_with(SUFFIX) {
        return Err("input is not an API request fixture".into());
    }
    parse_record(&input[PREFIX.len()..input.len() - SUFFIX.len()])
}

fn run(input_path: &str, iterations: u64) -> Result<String, String> {
    let first_data = fs::read(input_path).map_err(|error| format!("read input: {}", error))?;
    let first_input = std::str::from_utf8(&first_data).map_err(|error| format!("input is not UTF-8: {}", error))?;
    let mut output = String::new();
    if first_input.starts_with("{\"records\":[") {
        for _ in 0..iterations {
            let input = first_input;
            let records = parse_records(input)?;
            let mut active = 0usize;
            let mut units = 0i64;
            let mut gross = 0i64;
            for item in &records {
                if item.active {
                    active += 1;
                    units += item.quantity;
                    gross += item.price * item.quantity;
                }
            }
            output = format!(
                "{{\"records\":{},\"active\":{},\"units\":{},\"gross_cents\":{}}}",
                records.len(), active, units, gross
            );
        }
    } else if first_input.starts_with("{\"request\":{") {
        for _ in 0..iterations {
            let item = parse_request(first_input)?;
            let amount = if item.active { item.price * item.quantity } else { 0 };
            output = format!(
                "{{\"id\":{},\"accepted\":{},\"amount_cents\":{}}}",
                item.id, item.active, amount
            );
        }
    } else {
        let mut data = first_data;
        for i in 0..iterations {
            if i > 0 {
                data = fs::read(input_path).map_err(|error| format!("read input: {}", error))?;
            }
            let mut hash = 14695981039346656037u64;
            for value in &data {
                hash ^= u64::from(*value);
                hash = hash.wrapping_mul(1099511628211);
            }
            output = format!("{{\"bytes\":{},\"fnv1a64\":\"{:016x}\"}}", data.len(), hash);
        }
    }
    Ok(output)
}

fn main() {
    let mut input = String::new();
    let mut iterations = 0u64;
    let mut args = env::args().skip(1);
    while let Some(arg) = args.next() {
        match arg.as_str() {
            "--input" => input = args.next().unwrap_or_default(),
            "--iterations" => iterations = args.next().and_then(|value| value.parse().ok()).unwrap_or(0),
            _ => {}
        }
    }
    if input.is_empty() || iterations == 0 {
        eprintln!("--input and positive --iterations are required");
        process::exit(2);
    }
    match run(&input, iterations) {
        Ok(output) => println!("{}", output),
        Err(error) => {
            eprintln!("{}", error);
            process::exit(1);
        }
    }
}
