package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/viktoriakarta/golang-flashcart/internal/testutil"
)

func TestAPI(t *testing.T) {
	h := New(testutil.NewStore(t), Config{"user", "admin"})
	req := func(method, path, token, key, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := req("GET", "/api/v1/cart", "", "", ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	if w := req("POST", "/api/v1/products", "user", "", "{}"); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := req("PUT", "/api/v1/cart/keyboard", "user", "", "{\"quantity\":2}"); w.Code != 204 {
		t.Fatal(w.Code, w.Body)
	}
	if w := req("GET", "/api/v1/cart", "user", "", ""); w.Code != 200 || !strings.Contains(
		w.Body.String(),
		"\"quantity\":2",
	) {
		t.Fatal(w.Code, w.Body)
	}
	body := "{\"items\":[{\"product_id\":\"keyboard\",\"quantity\":2}]}"
	a := req("POST", "/api/v1/orders", "user", "abc", body)
	b := req("POST", "/api/v1/orders", "user", "abc", body)
	if a.Code != 201 || b.Code != 200 || a.Body.String() != b.Body.String() || b.Header().Get("Idempotency-Replayed") != "true" {
		t.Fatal(a.Code, b.Code, a.Body, b.Body)
	}
	if w := req(
		"POST",
		"/api/v1/orders",
		"user",
		"abc",
		"{\"items\":[{\"product_id\":\"keyboard\",\"quantity\":1}]}",
	); w.Code != 409 {
		t.Fatal(w.Code)
	}
	if w := req("POST", "/api/v1/orders", "user", "", body); w.Code != 400 {
		t.Fatal(w.Code)
	}
}

func TestRequestID(t *testing.T) {
	h := New(testutil.NewStore(t), Config{"user", "admin"})
	a, b := httptest.NewRecorder(), httptest.NewRecorder()
	h.ServeHTTP(a, httptest.NewRequest("GET", "/healthz", nil))
	h.ServeHTTP(b, httptest.NewRequest("GET", "/healthz", nil))
	if a.Header().Get("X-Request-ID") == "" || a.Header().Get("X-Request-ID") == b.Header().Get("X-Request-ID") {
		t.Fatal("request IDs missing or duplicated")
	}
}
