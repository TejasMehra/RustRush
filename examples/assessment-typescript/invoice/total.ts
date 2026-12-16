export function total(values: number[]): number {
    let result: number = 0;
    for (const value of values) {
        if (value > 0) {
            result += value * 3;
        }
    }
    return result;
}
