package sql

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	_ "github.com/lib/pq"
)

type Config struct {
	Username           string
	Password           string
	Host               string
	DBName             string
	SSL                string
	MaxOpenConnections int
	MaxIdleConnections int
}

func NewClient(config Config) (*sql.DB, error) {
	if strings.TrimSpace(config.Host) == "" || strings.TrimSpace(config.DBName) == "" {
		return nil, fmt.Errorf("database host and name are required")
	}
	host := config.Host
	if _, _, err := net.SplitHostPort(host); err != nil {
		host = net.JoinHostPort(strings.Trim(host, "[]"), "5432")
	}
	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(config.Username, config.Password),
		Host:   host,
		Path:   config.DBName,
	}
	query := url.Values{}
	sslmode := config.SSL
	if sslmode == "" {
		sslmode = "require"
	}
	query.Set("sslmode", sslmode)
	u.RawQuery = query.Encode()

	db, err := sql.Open("postgres", u.String())
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	if config.MaxOpenConnections > 0 {
		db.SetMaxOpenConns(config.MaxOpenConnections)
	}
	if config.MaxIdleConnections >= 0 {
		db.SetMaxIdleConns(config.MaxIdleConnections)
	}
	db.SetConnMaxLifetime(30 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to verify database connection: %w", err)
	}
	return db, nil
}
