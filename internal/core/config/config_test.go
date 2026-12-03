package config

import "testing"

func TestLoad(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/flashcart")
	t.Setenv("ADDR", "127.0.0.1:8081")
	t.Setenv("WORKERS", "6")
	t.Setenv("DEMO_RETRY", "1")
	t.Setenv("USER_TOKEN", "a")
	t.Setenv("ADMIN_TOKEN", "b")
	c, err := Load()
	if err != nil || c.Workers != 6 || !c.DemoRetry || c.Addr != "127.0.0.1:8081" {
		t.Fatalf("config: %+v %v", c, err)
	}
	t.Setenv("WORKERS", "0")
	if _, err = Load(); err == nil {
		t.Fatal("accepted invalid workers")
	}
	t.Setenv("WORKERS", "4")
	t.Setenv("ADMIN_TOKEN", "a")
	if _, err = Load(); err == nil {
		t.Fatal("accepted equal tokens")
	}
	t.Setenv("ADMIN_TOKEN", "b")
	t.Setenv("DATABASE_URL", "")
	if _, err = Load(); err == nil {
		t.Fatal("accepted empty database URL")
	}
}
