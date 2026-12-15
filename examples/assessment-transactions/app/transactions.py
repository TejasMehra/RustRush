def net_change(values: list[int]) -> int:
    change = 0
    if len(values) > 0:
        change = values[-1] - values[0]
    return change
