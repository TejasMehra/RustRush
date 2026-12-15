package invoice

func Total(values []int64) int64 {
	var total int64
	for _, value := range values {
		if value > 0 {
			total += value * 3
		}
	}
	return total
}
