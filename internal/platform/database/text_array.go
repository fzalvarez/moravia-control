package database

import (
	"database/sql/driver"
	"fmt"
	"strings"
)

// TextArray guarda un []string en una columna TEXT[] con su forma de texto
// ({stop,ticket_sale}). Solo sirve para identificadores, sin comas, comillas,
// llaves ni espacios (roles, códigos de permisos), así que no los escapa.
//
//	Roles database.TextArray `gorm:"type:text[]"`
type TextArray []string

func (a TextArray) Value() (driver.Value, error) {
	return "{" + strings.Join(a, ",") + "}", nil
}

func (a *TextArray) Scan(src any) error {
	var text string
	switch v := src.(type) {
	case string:
		text = v
	case []byte:
		text = string(v)
	default:
		return fmt.Errorf("cannot scan %T into a text array", src)
	}
	text = strings.TrimSuffix(strings.TrimPrefix(text, "{"), "}")
	if text == "" {
		*a = TextArray{}
		return nil
	}
	*a = strings.Split(text, ",")
	return nil
}
