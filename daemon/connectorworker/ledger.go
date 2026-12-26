package connectorworker

import (
	"context"
	"errors"
)

var (
	errRouteNotAllowed = errors.New("route not allowed")
	errAmbiguousRoute  = errors.New("ambiguous route")
	errInvalidEvent    = errors.New("invalid event")
)

type intakeOutcome uint8

const (
	accepted intakeOutcome = iota
	duplicate
	conflict
	saturated
)

type eventReceipt struct {
	ID     string
	Status string
	Run    string
	Code   string
	Job    string
}

type receiptKey struct {
	scope string
	event string
}

type workBinding struct {
	Route          string
	Consent        string
	ConsentExpires int64
	Revision       int
	Generation     int
	Agent          string
	Ward           string
	Session        string
	Reply          bool
	Retention      int
}

func (b workBinding) sameTarget(other workBinding) bool {
	b.Retention, other.Retention = 0, 0
	b.ConsentExpires, other.ConsentExpires = 0, 0
	return b == other
}

type workLimits struct {
	pending int
	session int
	replies int
}

// eventLedger poses one atomic operation. resolve is called only for a new
// identity, so route edits and capacity pressure cannot change retained receipts.
type eventLedger interface {
	accept(context.Context, receiptKey, []byte, workLimits, func() (workBinding, error)) (eventReceipt, intakeOutcome, error)
	lookup(context.Context, receiptKey) (eventReceipt, bool, error)
}
