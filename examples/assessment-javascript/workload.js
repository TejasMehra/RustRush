"use strict";
const fs = require("node:fs");
const { total } = require("./invoice/total");
const values = JSON.parse(fs.readFileSync("data/amounts.json", "utf8"));
console.log(total(values));
