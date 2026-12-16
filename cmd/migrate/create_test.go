package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScaffold(t *testing.T) {
	dir := t.TempDir()
	if scaffold(dir, "../x") == nil {
		t.Fatal("unsafe name")
	}
	if err := scaffold(dir, "first"); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, "000001_first.up.sql")
	if err := os.WriteFile(f, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := scaffold(dir, "second"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(f); err != nil || string(data) != "existing" {
		t.Fatal("overwritten")
	}
	if _, err := os.Stat(filepath.Join(dir, "000002_second.down.sql")); err != nil {
		t.Fatal(err)
	}
}
