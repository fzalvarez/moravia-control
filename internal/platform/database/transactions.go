package database

import (
	"context"

	"gorm.io/gorm"
)

type txKey struct{}

// Transactions ejecuta funciones dentro de una transacción compartida por
// todos los repositorios que usen Conn con el mismo contexto, sean del
// módulo que sean.
type Transactions struct {
	db *gorm.DB
}

func NewTransactions(db *gorm.DB) *Transactions {
	return &Transactions{db: db}
}

// InTransaction ejecuta fn en una transacción. Si fn devuelve error o entra en
// pánico, se revierte. Si ctx ya trae una transacción, la reutiliza en vez de
// anidar: todo se confirma o revierte junto con la transacción de afuera.
func (t *Transactions) InTransaction(ctx context.Context, fn func(ctx context.Context) error) error {
	if _, ok := ctx.Value(txKey{}).(*gorm.DB); ok {
		return fn(ctx)
	}
	return t.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(context.WithValue(ctx, txKey{}, tx))
	})
}

// Conn devuelve la transacción activa en ctx o, si no hay, db, siempre con el
// contexto ctx. Todo repositorio consulta a través de ella. Usar ctx y no el
// contexto con el que se abrió la transacción importa: el tenant puede ponerse
// después de abrir la transacción.
func Conn(ctx context.Context, db *gorm.DB) *gorm.DB {
	if tx, ok := ctx.Value(txKey{}).(*gorm.DB); ok {
		return tx.WithContext(ctx)
	}
	return db.WithContext(ctx)
}
