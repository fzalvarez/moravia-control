package application

import "testing"

func TestCheckPassword(t *testing.T) {
	for _, valid := range []string{"Temporal123", "abcdefg1", "Contraseña9"} {
		if err := CheckPassword("password", valid); err != nil {
			t.Errorf("%q must be valid: %v", valid, err)
		}
	}
	for _, invalid := range []string{"", "Corta1", "sololetras", "12345678", string(make([]byte, 73))} {
		if err := CheckPassword("password", invalid); err == nil {
			t.Errorf("%q must be rejected", invalid)
		}
	}
}

func TestNormalizeUsername(t *testing.T) {
	if got, err := normalizeUsername("  Ana.Torres "); err != nil || got != "ana.torres" {
		t.Errorf("normalizeUsername = %q, %v", got, err)
	}
	for _, invalid := range []string{"ab", "con espacio", "ñandu", "x/y"} {
		if _, err := normalizeUsername(invalid); err == nil {
			t.Errorf("%q must be rejected", invalid)
		}
	}
}
