package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRenderUserSQL(t *testing.T) {
	sql := renderUserSQL("alice", "$2a$10$hash", "")

	assert.Contains(t, sql, "INSERT INTO users")
	assert.Contains(t, sql, "('alice', '$2a$10$hash', '', '{}', false)")

	quoted := renderUserSQL("o'brien", "hash", "SECRET")
	assert.Contains(t, quoted, "'o''brien'")
}
