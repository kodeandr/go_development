package config

import (
	"net"
	"net/url"
	"os"
)

func Get(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func Database(defaultUser string) string {
	if value := os.Getenv("DATABASE_URL"); value != "" {
		return value
	}
	dsn := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(Get("DB_USER", defaultUser), os.Getenv("DB_PASSWORD")),
		Host:     net.JoinHostPort(Get("DB_HOST", "localhost"), Get("DB_PORT", "5432")),
		Path:     "/" + Get("DB_NAME", "cashcraft"),
		RawQuery: url.Values{"sslmode": {Get("DB_SSLMODE", "disable")}}.Encode(),
	}
	return dsn.String()
}
