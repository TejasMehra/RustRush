"use strict";

const fs = require("node:fs");

const LIMIT_PRICE = 1_000_000;
const LIMIT_QUANTITY = 10_000;

function parseRecord(body) {
  const fields = body.split(",");
  const names = ["id", "active", "unit_price_cents", "quantity"];
  if (fields.length !== names.length) {
    throw new Error("record must contain id, active, unit_price_cents, and quantity");
  }
  const values = [];
  fields.forEach((field, index) => {
    const pair = field.split(":");
    if (pair.length !== 2 || pair[0] !== `"${names[index]}"`) {
      throw new Error(`record field ${index + 1} is invalid`);
    }
    values.push(pair[1]);
  });
  if (!/^(0|[1-9][0-9]*|-[1-9][0-9]*)$/.test(values[0]) ||
      !/^(0|[1-9][0-9]*|-[1-9][0-9]*)$/.test(values[2]) ||
      !/^(0|[1-9][0-9]*|-[1-9][0-9]*)$/.test(values[3])) {
    throw new Error("id, unit_price_cents, and quantity must be integers");
  }
  if (values[1] !== "true" && values[1] !== "false") {
    throw new Error("active must be a boolean");
  }
  const id = Number(values[0]);
  const price = Number(values[2]);
  const quantity = Number(values[3]);
  if (!Number.isSafeInteger(id) || !Number.isSafeInteger(price) || !Number.isSafeInteger(quantity) ||
      id <= 0 || id > 1_000_000_000 || price < 0 || price > LIMIT_PRICE || quantity < 0 || quantity > LIMIT_QUANTITY) {
    throw new Error("record values are outside the supported range");
  }
  return { id, active: values[1] === "true", price, quantity };
}

function parseRecords(text) {
  text = text.trim();
  const prefix = '{"records":[';
  const suffix = ']}';
  if (!text.startsWith(prefix) || !text.endsWith(suffix)) {
    throw new Error("input is not a records fixture");
  }
  const body = text.slice(prefix.length, -suffix.length);
  if (!body) {
    throw new Error("records must not be empty");
  }
  const parts = body.split("},{");
  if (parts.length > 1000) {
    throw new Error("records must contain at most 1000 entries");
  }
  return parts.map((part, index, allParts) => {
    if (index === 0) part = part.replace(/^\{/, "");
    if (index === allParts.length - 1) part = part.replace(/\}$/, "");
    try {
      return parseRecord(part);
    } catch (error) {
      throw new Error(`record ${index + 1}: ${error.message}`);
    }
  });
}

function parseRequest(text) {
  text = text.trim();
  const prefix = '{"request":{';
  const suffix = '}}';
  if (!text.startsWith(prefix) || !text.endsWith(suffix)) {
    throw new Error("input is not an API request fixture");
  }
  return parseRecord(text.slice(prefix.length, -suffix.length));
}

function run(inputPath, iterations) {
  const firstData = fs.readFileSync(inputPath);
  const firstText = firstData.toString("ascii");
  let output = "";
  if (firstText.startsWith('{"records":[')) {
    for (let i = 0; i < iterations; i++) {
      const text = firstText;
      const records = parseRecords(text);
      let active = 0;
      let units = 0;
      let gross = 0;
      for (const item of records) {
        if (item.active) {
          active++;
          units += item.quantity;
          gross += item.price * item.quantity;
        }
      }
      output = `{"records":${records.length},"active":${active},"units":${units},"gross_cents":${gross}}`;
    }
  } else if (firstText.startsWith('{"request":{')) {
    for (let i = 0; i < iterations; i++) {
      const text = firstText;
      const item = parseRequest(text);
      const amount = item.active ? item.price * item.quantity : 0;
      output = `{"id":${item.id},"accepted":${item.active},"amount_cents":${amount}}`;
    }
  } else {
    let data = firstData;
    for (let i = 0; i < iterations; i++) {
      if (i > 0) data = fs.readFileSync(inputPath);
      let hash = 14695981039346656037n;
      for (const value of data) {
        hash = ((hash ^ BigInt(value)) * 1099511628211n) & 0xffffffffffffffffn;
      }
      output = `{"bytes":${data.length},"fnv1a64":"${hash.toString(16).padStart(16, "0")}"}`;
    }
  }
  return output;
}

function main() {
  let inputPath = "";
  let iterations = 0;
  for (let i = 2; i < process.argv.length; i++) {
    if (process.argv[i] === "--input") inputPath = process.argv[++i] || "";
    else if (process.argv[i] === "--iterations") iterations = Number(process.argv[++i]);
  }
  if (!inputPath || !Number.isSafeInteger(iterations) || iterations <= 0) {
    console.error("--input and positive --iterations are required");
    process.exit(2);
  }
  try {
    console.log(run(inputPath, iterations));
  } catch (error) {
    console.error(error.message);
    process.exit(1);
  }
}

main();
