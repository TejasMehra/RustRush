"use strict";
const fs = require("node:fs");
const sourceOf = Function.prototype.toString;
const apply = Reflect.apply;
const getDescriptor = Object.getOwnPropertyDescriptor;
const getPrototype = Object.getPrototypeOf;
const defineProperty = Object.defineProperty;
const isArray = Array.isArray;
const parseJSON = JSON.parse;
const filter = Array.prototype.filter;
const constructor = Array.prototype.constructor;
const species = getDescriptor(Array, Symbol.species);
const weakGet = WeakMap.prototype.get;
const weakSet = WeakMap.prototype.set;
const write = process.stdout.write.bind(process.stdout);
const target = process.argv[2];
const name = process.argv[3];
const mode = process.argv[4];
const batch = Number(process.argv[5]);
const expectedSource = process.argv[6] || "";
const key = process.argv[7];
process.stdout.write = () => true;
const exportsObject = require(target);
const descriptor = getDescriptor(exportsObject, name) || getDescriptor(exportsObject, "default");
if (!descriptor || typeof descriptor.value !== "function" || descriptor.value.name !== name) {
    throw new Error("selected function must be a matching named export or named default export");
}
const fn = descriptor.value;
const source = apply(sourceOf, fn, []);
if (expectedSource && source !== Buffer.from(expectedSource, "base64").toString("utf8")) {
    throw new Error("loaded function changed since profiling");
}
const currentSpecies = getDescriptor(Array, Symbol.species);
if (Array.prototype.filter !== filter || Array.prototype.constructor !== constructor ||
    !currentSpecies || !species || currentSpecies.get !== species.get || currentSpecies.set !== species.set ||
    currentSpecies.value !== species.value) {
    throw new Error("record assessment requires unmodified Array filter and species");
}
if (mode === "source") {
    write(JSON.stringify({source}) + "\n");
    process.exit(0);
}
if (!key) throw new Error("missing record key");
const tokens = fs.readFileSync(0, "utf8").trim().split(/\s+/);
let index = 0;
const count = Number(tokens[index++]);
const cases = [];
for (let i = 0; i < count; i++) {
    const length = Number(tokens[index++]);
    const values = [];
    const encodings = new WeakMap();
    for (let j = 0; j < length; j++) {
        const raw = tokens[index++];
        index += 2;
        const value = parseJSON(Buffer.from(raw.slice(1), "hex").toString("utf8"));
        // A missing own field only behaves like undefined without a prototype lookup hit.
        if (!getDescriptor(value, key) && key in value) {
            throw new Error("inherited record fields are unsupported");
        }
        defineProperty(values, j, {value, writable: true, enumerable: true, configurable: true});
        apply(weakSet, encodings, [value, raw]);
    }
    if (getPrototype(values) !== Array.prototype) throw new Error("unexpected array prototype");
    const result = fn(values);
    if (!isArray(result)) throw new Error("expected an array of unchanged input records");
    for (let j = 0; j < result.length; j++) {
        if (typeof result[j] !== "object" || result[j] === null ||
            apply(weakGet, encodings, [result[j]]) === undefined) {
            throw new Error("expected an array of unchanged input records");
        }
    }
    defineProperty(cases, cases.length, {value: {values, encodings, result}, writable: true, enumerable: true, configurable: true});
}
function same(actual, expected) {
    if (!isArray(actual) || actual.length !== expected.length) return false;
    for (let i = 0; i < actual.length; i++) if (actual[i] !== expected[i]) return false;
    return true;
}
for (let j = 0; j < cases.length; j++) {
    const item = cases[j];
    for (let i = 0; i < 100; i++) {
        if (!same(fn(item.values), item.result)) throw new Error("nondeterministic output during warm-up");
    }
}
if (mode === "measure") {
    fs.writeSync(3, "R");
    const signal = Buffer.alloc(1);
    if (fs.readSync(4, signal, 0, 1, null) !== 1 || signal[0] !== 83) {
        throw new Error("measurement synchronization failed");
    }
}
for (let j = 0; j < cases.length; j++) {
    const item = cases[j];
    for (let i = 0; i < batch * (mode === "profile" ? 10 : 1); i++) {
        if (!same(fn(item.values), item.result)) throw new Error("nondeterministic output");
    }
    if (mode === "measure") {
        const output = [];
        for (let i = 0; i < item.result.length; i++) {
            defineProperty(output, i, {value: apply(weakGet, item.encodings, [item.result[i]]), writable: true, enumerable: true, configurable: true});
        }
        write(output.join(",") + "\n");
    }
}
if (mode === "profile") write(JSON.stringify({source}) + "\n");
