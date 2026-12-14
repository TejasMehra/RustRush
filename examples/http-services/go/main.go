package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

func aggregate(body []byte) (string, bool) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return "", false
	}
	var values []int
	var minimum int
	seen := map[string]bool{}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return "", false
		}
		name, ok := key.(string)
		if !ok || seen[name] {
			return "", false
		}
		seen[name] = true
		var raw json.RawMessage
		if decoder.Decode(&raw) != nil {
			return "", false
		}
		switch name {
		case "values":
			var items []json.RawMessage
			if json.Unmarshal(raw, &items) != nil || len(items) == 0 || len(items) > 100 {
				return "", false
			}
			for _, item := range items {
				var value int
				if bytes.Equal(bytes.TrimSpace(item), []byte("null")) || json.Unmarshal(item, &value) != nil || value < -1000000 || value > 1000000 {
					return "", false
				}
				values = append(values, value)
			}
		case "minimum":
			if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || json.Unmarshal(raw, &minimum) != nil || minimum < -1000000 || minimum > 1000000 {
				return "", false
			}
		default:
			return "", false
		}
	}
	token, err = decoder.Token()
	if err != nil || token != json.Delim('}') || !seen["values"] || !seen["minimum"] {
		return "", false
	}
	if decoder.Decode(new(json.RawMessage)) != io.EOF {
		return "", false
	}
	count, sum, min, max := 0, 0, 1000001, -1000001
	for _, value := range values {
		if value < minimum {
			continue
		}
		count++
		sum += value
		if value < min {
			min = value
		}
		if value > max {
			max = value
		}
	}
	if count == 0 {
		return `{"count":0,"sum":0,"min":null,"max":null}`, true
	}
	return fmt.Sprintf(`{"count":%d,"sum":%d,"min":%d,"max":%d}`, count, sum, min, max), true
}

func respond(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	io.WriteString(w, body)
}

func handler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" && r.URL.RequestURI() == "/ready" {
		respond(w, 200, `{"ready":true}`)
		return
	}
	if r.Method != "POST" || r.URL.RequestURI() != "/aggregate" {
		respond(w, 404, `{"error":"not found"}`)
		return
	}
	if len(r.TransferEncoding) != 0 || r.ContentLength < 0 || len(r.Header.Values("Content-Length")) != 1 {
		respond(w, 411, `{"error":"content length required"}`)
		return
	}
	if r.ContentLength > 1024 {
		respond(w, 413, `{"error":"body too large"}`)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1025))
	if err != nil || len(body) != int(r.ContentLength) {
		respond(w, 400, `{"error":"invalid input"}`)
		return
	}
	result, ok := aggregate(body)
	if !ok {
		respond(w, 400, `{"error":"invalid input"}`)
		return
	}
	respond(w, 200, result)
}

func main() {
	http.HandleFunc("/", handler)
	if err := http.ListenAndServe("0.0.0.0:8080", nil); err != nil {
		panic(err)
	}
}
