package main

import (
	"os"
	"testing"
)

func TestTypesUpToDate(t *testing.T) {
	have, err := os.ReadFile("../../../web/src/lib/api-types.ts")
	if err != nil {
		t.Fatal(err)
	}
	if string(have) != Generate() {
		t.Fatal("web/src/lib/api-types.ts is out of date: run `go generate ./internal/api`")
	}
}
