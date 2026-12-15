"use strict";

function total(values) {
    let result = 0;
    for (const value of values) {
        if (value > 0) {
            result += value * 3;
        }
    }
    return result;
}

module.exports = { total };
