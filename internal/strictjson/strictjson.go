// Package strictjson provides the strict structural JSON scan shared by
// contracts that must reject duplicate keys, non-object documents and
// trailing data. encoding/json silently accepts {"a":1,"a":2}; signed
// contracts in this repository must not.
package strictjson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

type Kind string

const (
	KindMalformed Kind = "MALFORMED_JSON"
	KindNotObject Kind = "NOT_AN_OBJECT"
	KindDuplicate Kind = "DUPLICATE_KEY"
	KindTrailing  Kind = "TRAILING_DATA"
)

// Error reports a structural scan failure. Key carries the offending object
// key for KindDuplicate; callers map Kind onto their own domain error codes.
type Error struct {
	Kind Kind
	Key  string
}

func (e *Error) Error() string {
	switch e.Kind {
	case KindDuplicate:
		return fmt.Sprintf("duplicate JSON key %q", e.Key)
	case KindNotObject:
		return "document must be a single JSON object"
	case KindTrailing:
		return "trailing data after the JSON object"
	default:
		return "malformed JSON"
	}
}

// Scan verifies raw is exactly one JSON object whose keys are unique at every
// nesting level, with no trailing data after the closing brace.
func Scan(raw []byte) *Error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return &Error{Kind: KindMalformed}
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return &Error{Kind: KindNotObject}
	}
	if err := scanMembers(dec); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return &Error{Kind: KindTrailing}
	}
	return nil
}

func scanMembers(dec *json.Decoder) *Error {
	seen := map[string]struct{}{}
	for {
		tok, err := dec.Token()
		if err != nil {
			return &Error{Kind: KindMalformed}
		}
		if d, ok := tok.(json.Delim); ok {
			if d == '}' {
				return nil
			}
			return &Error{Kind: KindMalformed}
		}
		key, _ := tok.(string)
		if _, dup := seen[key]; dup {
			return &Error{Kind: KindDuplicate, Key: key}
		}
		seen[key] = struct{}{}
		if err := scanValue(dec); err != nil {
			return err
		}
	}
}

func scanValue(dec *json.Decoder) *Error {
	tok, err := dec.Token()
	if err != nil {
		return &Error{Kind: KindMalformed}
	}
	d, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	switch d {
	case '{':
		return scanMembers(dec)
	case '[':
		for dec.More() {
			if err := scanValue(dec); err != nil {
				return err
			}
		}
		if _, err := dec.Token(); err != nil {
			return &Error{Kind: KindMalformed}
		}
		return nil
	default:
		return &Error{Kind: KindMalformed}
	}
}
