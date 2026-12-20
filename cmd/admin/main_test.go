package main

import (
	"errors"
	"strings"
	"testing"

	"moravia-control/pkg/apperror"
)

func TestDescribe(t *testing.T) {
	err := apperror.Validation(apperror.InvalidField{Field: "password", Rule: "password"})
	got := describe(err)
	if !strings.Contains(got, "INVALID_DATA") || !strings.Contains(got, "- password (password): 8 to 72 characters") {
		t.Errorf("describe = %q", got)
	}
	if got := describe(errors.New("plain")); got != "plain" {
		t.Errorf("a plain error must stay as it is: %q", got)
	}
}
