// Package httpapi translates HTTP requests into domain operations.
package httpapi

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/viktoriakarta/golang-flashcart/internal/core/domain"
	"github.com/viktoriakarta/golang-flashcart/internal/core/logger"
	cart "github.com/viktoriakarta/golang-flashcart/internal/features/cart/service"
	orders "github.com/viktoriakarta/golang-flashcart/internal/features/orders/service"
	products "github.com/viktoriakarta/golang-flashcart/internal/features/products/service"
)

type Config struct {
	UserToken  string
	AdminToken string
}

type API struct {
	store           shop.Store
	cfg             Config
	productsService products.Service
	cartService     cart.Service
	ordersService   orders.Service
}

func New(s shop.Store, c Config) http.Handler {
	a := &API{
		store:           s,
		cfg:             c,
		productsService: products.New(s),
		cartService:     cart.New(s),
		ordersService:   orders.New(s),
	}
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.Ping(r.Context()); err != nil {
			respond(w, 503, map[string]string{"error": "storage unavailable"})
			return
		}
		respond(w, 200, map[string]string{"status": "ok"})
	})
	m.HandleFunc("GET /api/v1/products", a.products)
	m.HandleFunc("POST /api/v1/products", a.createProduct)
	m.HandleFunc("GET /api/v1/cart", a.cart)
	m.HandleFunc("PUT /api/v1/cart/{id}", a.setCart)
	m.HandleFunc("POST /api/v1/orders", a.createOrder)
	m.HandleFunc("GET /api/v1/orders/{id}", a.getOrder)
	m.HandleFunc("GET /api/v1/admin/outbox", a.stats)
	return middleware(m)
}

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	status := 500
	msg := "internal error"
	switch {
	case errors.Is(err, shop.ErrInvalid):
		status = 400
		msg = err.Error()
	case errors.Is(err, shop.ErrNotFound):
		status = 404
		msg = err.Error()
	case errors.Is(err, shop.ErrStock), errors.Is(err, shop.ErrConflict), errors.Is(err, shop.ErrProductExists):
		status = 409
		msg = err.Error()
	default:
		logger.Error("request failed", "error", err)
	}
	respond(w, status, map[string]string{"error": msg})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(v); err != nil {
		fail(w, shop.ErrInvalid)
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF || !validateDTO(v) {
		fail(w, shop.ErrInvalid)
		return false
	}
	return true
}

func (a *API) auth(w http.ResponseWriter, r *http.Request, admin bool) (string, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if ok && a.cfg.AdminToken != "" && subtle.ConstantTimeCompare([]byte(token), []byte(a.cfg.AdminToken)) == 1 {
		return "admin", true
	}
	if ok && a.cfg.UserToken != "" && subtle.ConstantTimeCompare([]byte(token), []byte(a.cfg.UserToken)) == 1 {
		if !admin {
			return "customer", true
		}
		respond(w, 403, map[string]string{"error": "admin required"})
		return "", false
	}
	w.Header().Set("WWW-Authenticate", "Bearer")
	respond(w, 401, map[string]string{"error": "unauthorized"})
	return "", false
}

func (a *API) products(w http.ResponseWriter, r *http.Request) {
	products, err := a.productsService.List(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, 200, products)
}

func (a *API) createProduct(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.auth(w, r, true); !ok {
		return
	}
	var product shop.Product
	if !decode(w, r, &product) {
		return
	}
	if err := a.productsService.Create(r.Context(), product); err != nil {
		fail(w, err)
		return
	}
	respond(w, 201, product)
}

func (a *API) cart(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.auth(w, r, false)
	if !ok {
		return
	}
	v, err := a.cartService.Get(r.Context(), userID)
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, 200, v)
}

func (a *API) setCart(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.auth(w, r, false)
	if !ok {
		return
	}
	var v struct {
		Quantity *int `json:"quantity" validate:"required,gte=0,lte=1000"`
	}
	if !decode(w, r, &v) {
		return
	}
	id := r.PathValue("id")
	if v.Quantity == nil {
		fail(w, shop.ErrInvalid)
		return
	}
	item := shop.Item{
		ProductID: id,
		Quantity:  *v.Quantity,
	}
	if err := a.cartService.Set(r.Context(), userID, item); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(204)
}

func (a *API) createOrder(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.auth(w, r, false)
	if !ok {
		return
	}
	key := r.Header.Get("Idempotency-Key")
	var v struct {
		Items []shop.Item `json:"items" validate:"required,min=1,max=100,dive"`
	}
	if !decode(w, r, &v) {
		return
	}
	order, replay, err := a.ordersService.Create(
		r.Context(),
		userID,
		key,
		v.Items,
	)
	if err != nil {
		fail(w, err)
		return
	}
	status := 201
	if replay {
		status = 200
		w.Header().Set("Idempotency-Replayed", "true")
	}
	respond(w, status, order)
}

func (a *API) getOrder(w http.ResponseWriter, r *http.Request) {
	userID, ok := a.auth(w, r, false)
	if !ok {
		return
	}
	order, err := a.ordersService.Get(r.Context(), userID, r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, 200, order)
}

func (a *API) stats(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.auth(w, r, true); !ok {
		return
	}
	v, err := a.store.Stats(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	respond(w, 200, v)
}
