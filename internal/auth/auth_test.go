package auth

import (
	"testing"
	"time"
)

func TestCheckPassword(t *testing.T) {
	a := &Auth{password: "secret"}
	if !a.checkPassword("secret") {
		t.Fatal("correct password should match")
	}
	if a.checkPassword("nope") {
		t.Fatal("wrong password should not match")
	}
	if a.checkPassword("") {
		t.Fatal("empty password should not match a set password")
	}
}

func TestSqlTime(t *testing.T) {
	got := sqlTime(time.Date(2026, 7, 20, 15, 4, 5, 0, time.UTC))
	if got != "2026-07-20 15:04:05" {
		t.Fatalf("sqlTime = %q, want 2026-07-20 15:04:05", got)
	}
}

func TestRandTokenUnique(t *testing.T) {
	if randToken(32) == randToken(32) {
		t.Fatal("tokens should be unique")
	}
	if len(randBytes(16)) != 16 {
		t.Fatal("randBytes length")
	}
}
