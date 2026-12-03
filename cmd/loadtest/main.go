package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"time"

	shop "github.com/viktoriakarta/golang-flashcart/internal/core/domain"
)

func main() {
	url := flag.String("url", "http://127.0.0.1:8080", "API base URL")
	n := flag.Int("n", 50, "concurrent requests")
	stock := flag.Int("stock", 10, "initial stock")
	flag.Parse()
	if *n < 1 || *n > 1000 || *stock < 1 || *stock > 1000000 {
		panic("invalid flags")
	}
	userToken := os.Getenv("USER_TOKEN")
	if userToken == "" {
		userToken = "demo-user"
	}
	adminToken := os.Getenv("ADMIN_TOKEN")
	if adminToken == "" {
		adminToken = "demo-admin"
	}
	id, err := shop.ID()
	if err != nil {
		panic(err)
	}
	id = "load-" + id
	client := &http.Client{Timeout: 15 * time.Second}
	send := func(path, token, key string, v any) (int, []byte, error) {
		b, err := json.Marshal(v)
		if err != nil {
			return 0, nil, err
		}
		r, err := http.NewRequest("POST", *url+path, bytes.NewReader(b))
		if err != nil {
			return 0, nil, err
		}
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		res, err := client.Do(r)
		if err != nil {
			return 0, nil, err
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		return res.StatusCode, data, err
	}
	code, body, err := send(
		"/api/v1/products",
		adminToken,
		"",
		shop.Product{
			ID:    id,
			Name:  "Load test product",
			Price: 100,
			Stock: *stock,
		},
	)
	if err != nil || code != 201 {
		fmt.Fprintf(os.Stderr, "seed: %d %s %v\n", code, body, err)
		os.Exit(1)
	}
	var success, conflict, other atomic.Int64
	var wg sync.WaitGroup
	start := make(chan struct{})
	t := time.Now()
	for i := 0; i < *n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			code, _, err := send(
				"/api/v1/orders",
				userToken,
				fmt.Sprintf("%s-%d", id, i),
				map[string]any{"items": []shop.Item{{
					ProductID: id,
					Quantity:  1,
				}}},
			)
			switch {
			case err == nil && code == 201:
				success.Add(1)
			case err == nil && code == 409:
				conflict.Add(1)
			default:
				other.Add(1)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	fmt.Printf(
		"requests=%d stock=%d created=%d rejected=%d other=%d elapsed=%s\n",
		*n,
		*stock,
		success.Load(),
		conflict.Load(),
		other.Load(),
		time.Since(t),
	)
	if success.Load() != int64(min(*n, *stock)) || conflict.Load() != int64(max(*n-*stock, 0)) || other.Load() != 0 {
		os.Exit(1)
	}
}
