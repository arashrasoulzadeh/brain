package database

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
)

var functionTransactionName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)

// BindFunctionTransaction validates a staged transaction and namespaces the
// retry key to the trusted function name. The original actor and project are
// separately bound by the broker and transaction journal.
func BindFunctionTransaction(name string, payload []byte) (json.RawMessage, error) {
	if !functionTransactionName.MatchString(name) || len(payload) > 256*1024 {
		return nil, ErrQuery
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(payload, &fields) != nil || len(fields) != 2 || fields["operations"] == nil || fields["idempotency_key"] == nil {
		return nil, ErrQuery
	}
	command, err := DecodeCommand("records.transaction", payload)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(name + "\x00" + command.IdempotencyKey))
	fields["idempotency_key"], err = json.Marshal("function-" + hex.EncodeToString(sum[:]))
	if err != nil {
		return nil, err
	}
	bound, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	if _, err := DecodeCommand("records.transaction", bound); err != nil {
		return nil, err
	}
	return bound, nil
}
