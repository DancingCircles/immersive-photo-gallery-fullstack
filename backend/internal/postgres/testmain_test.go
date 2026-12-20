package postgres_test

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	if value := os.Getenv("TEST_DATABASE_URL"); value != "" {
		if err := validateTestDatabaseURL(value); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
	}
	os.Exit(m.Run())
}

func validateTestDatabaseURL(value string) error {
	parsed, err := url.Parse(value)
	if err != nil {
		return fmt.Errorf("invalid TEST_DATABASE_URL: %w", err)
	}
	name := strings.Trim(parsed.Path, "/")
	if strings.HasPrefix(name, "test_") || strings.HasPrefix(name, "audit_") {
		return nil
	}
	return fmt.Errorf("refusing destructive PostgreSQL tests against database %q: TEST_DATABASE_URL must use a test_ or audit_ database", name)
}
