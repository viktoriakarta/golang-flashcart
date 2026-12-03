package config

import (
	"fmt"
	"strings"

	"github.com/kelseyhightower/envconfig"
)

type Config struct {
	Addr        string `envconfig:"ADDR" default:"127.0.0.1:8080"`
	DatabaseURL string `envconfig:"DATABASE_URL"`
	UserToken   string `envconfig:"USER_TOKEN" default:"demo-user"`
	AdminToken  string `envconfig:"ADMIN_TOKEN" default:"demo-admin"`
	Workers     int    `envconfig:"WORKERS" default:"4"`
	DemoRetry   bool   `envconfig:"DEMO_RETRY" default:"false"`
}

func Load() (Config, error) {
	var cfg Config
	if err := envconfig.Process("", &cfg); err != nil {
		return cfg, err
	}
	return cfg, cfg.Validate()
}

func (c Config) Validate() error {
	if strings.TrimSpace(c.DatabaseURL) == "" {
		return fmt.Errorf("DATABASE_URL must not be empty")
	}

	if c.Workers < 1 || c.Workers > 32 {
		return fmt.Errorf("WORKERS must be 1..32")
	}
	if c.UserToken == "" || c.AdminToken == "" || c.UserToken == c.AdminToken {
		return fmt.Errorf("tokens must be nonempty and differ")
	}
	if c.Addr == "" {
		return fmt.Errorf("ADDR must not be empty")
	}
	return nil
}
