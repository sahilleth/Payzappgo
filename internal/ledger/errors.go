package ledger

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type Code string

func (c Code) Error() string { return string(c) }

const (
	ErrAccount     Code = "account not found"
	ErrJournal     Code = "journal not found"
	ErrWallet      Code = "duplicate wallet"
	ErrReference   Code = "duplicate transaction reference"
	ErrAmount      Code = "invalid monetary amount"
	ErrCurrency    Code = "invalid currency"
	ErrMismatch    Code = "currency mismatch"
	ErrUnbalanced  Code = "unbalanced journal"
	ErrState       Code = "invalid journal state"
	ErrImmutable   Code = "immutable journal"
	ErrFunds       Code = "insufficient funds"
	ErrReversal    Code = "duplicate reversal"
	ErrConflict    Code = "transaction conflict"
	ErrUnavailable Code = "database unavailable"
	ErrInvalid     Code = "invalid ledger input"
	ErrCommit      Code = "unknown commit outcome"
	ErrStorage     Code = "ledger operation failed"
)

// failure exposes only the domain code when printed. Unwrap only for diagnostics.
type failure struct {
	code  Code
	cause error
}

func (e *failure) Error() string        { return e.code.Error() }
func (e *failure) Unwrap() error        { return e.cause }
func (e *failure) Is(target error) bool { return target == e.code }

func classify(p *pgconn.PgError) Code {
	switch p.Code {
	case "40001", "40P01":
		return ErrConflict
	case "23001":
		return ErrImmutable
	case "22003":
		return ErrAmount
	case "23505":
		switch p.ConstraintName {
		case "wallet_owner_currency":
			return ErrWallet
		case "transactions_reference_key":
			return ErrReference
		case "posted_reversal":
			return ErrReversal
		}
	case "23514":
		switch p.ConstraintName {
		case "journal_balanced":
			return ErrUnbalanced
		case "wallet_nonnegative":
			return ErrFunds
		case "balance_range", "minor_amount_check":
			return ErrAmount
		case "currency_code_check":
			return ErrCurrency
		case "exact_reversal":
			return ErrState
		}
		return ErrInvalid
	case "23503":
		return ErrMismatch
	case "57P01", "57P02", "57P03", "53300":
		return ErrUnavailable
	}
	if len(p.Code) == 5 && p.Code[:2] == "08" {
		return ErrUnavailable
	}
	return ErrStorage
}
func mapped(err error, missing Code) error {
	if err == nil {
		return nil
	}
	switch err.(type) {
	case Code, *failure:
		return err
	}
	var p *pgconn.PgError
	code := ErrUnavailable
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case errors.Is(err, pgx.ErrNoRows):
		code = missing
	case errors.As(err, &p):
		code = classify(p)
	}
	return &failure{code, err}
}
