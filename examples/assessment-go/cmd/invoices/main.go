package main

import (
	"encoding/json"
	"fmt"
	"os"

	"example.com/assessment-invoices/invoice"
)

func main() {
	data, err := os.ReadFile("data/amounts.json")
	if err != nil {
		panic(err)
	}
	var amounts []int64
	if err := json.Unmarshal(data, &amounts); err != nil {
		panic(err)
	}
	fmt.Println(invoice.Total(amounts))
}
