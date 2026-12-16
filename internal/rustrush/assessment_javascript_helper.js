"use strict";
const fs = require("node:fs");
const functionSource = Function.prototype.toString;
const apply = Reflect.apply;
const write = process.stdout.write.bind(process.stdout);
const target = process.argv[2];
const name = process.argv[3];
const mode = process.argv[4];
const batch = Number(process.argv[5]);
const expectedSource = process.argv[6] || "";
process.stdout.write = () => true;
const exportsObject = require(target);
const descriptor = Object.getOwnPropertyDescriptor(exportsObject, name) ||
    Object.getOwnPropertyDescriptor(exportsObject, "default");
if (!descriptor || typeof descriptor.value !== "function" || descriptor.value.name !== name) {
    throw new Error("selected function must be a matching named export or named default export");
}
const fn = descriptor.value;
const source = apply(functionSource, fn, []);
if (expectedSource && source !== Buffer.from(expectedSource, "base64").toString("utf8")) {
    throw new Error("loaded function changed since profiling");
}
const input = fs.readFileSync(0, "utf8").trim().split(/\s+/).map(Number);
let index = 0;
const count = input[index++];
const cases = [];
for (let i = 0; i < count; i++) {
    const length = input[index++];
    const values = input.slice(index, index + length);
    index += length;
    const result = fn(values);
    if (!Number.isSafeInteger(result)) throw new Error("result must be a safe integer");
    cases.push({values, result});
}
for (const item of cases) {
    for (let i = 0; i < 20000; i++) {
        if (!Object.is(fn(item.values), item.result)) {
            throw new Error("nondeterministic output during warm-up");
        }
    }
}
if (mode === "measure") {
    fs.writeSync(3, "R");
    const signal = Buffer.alloc(1);
    if (fs.readSync(4, signal, 0, 1, null) !== 1 || signal[0] !== 83) {
        throw new Error("measurement synchronization failed");
    }
}
for (const item of cases) {
    for (let i = 0; i < batch * (mode === "profile" ? 10 : 1); i++) {
        if (!Object.is(fn(item.values), item.result)) {
            throw new Error("nondeterministic output");
        }
    }
    if (mode === "measure") write(String(item.result) + "\n");
}
if (mode === "profile") write(JSON.stringify({source}) + "\n");
