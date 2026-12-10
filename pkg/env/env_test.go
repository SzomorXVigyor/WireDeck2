package env

import (
	"testing"
	"time"
)

func TestReaders(t *testing.T) {
	t.Setenv("S", "  v ")
	t.Setenv("B_YES", "YES")
	t.Setenv("B_NO", "off")
	t.Setenv("I", "42")
	t.Setenv("I_BAD", "-3")
	t.Setenv("D", "90s")
	t.Setenv("D_DAYS", "30d")
	t.Setenv("D_BAD", "1.5d")

	if Get("S", "x") != "v" || Get("UNSET_X", "x") != "x" {
		t.Error("Get")
	}
	if !Bool("B_YES", false) || Bool("B_NO", true) || !Bool("UNSET_X", true) {
		t.Error("Bool")
	}
	if Int("I", 1) != 42 || Int("I_BAD", 1) != 1 {
		t.Error("Int")
	}
	if Duration("D", 0) != 90*time.Second || Duration("D_DAYS", 0) != 30*24*time.Hour || Duration("D_BAD", time.Hour) != time.Hour {
		t.Error("Duration")
	}
}
