package license

import (
	"fmt"
)

// Fixed machine-readable rejection codes for the cluster license contract
// (docs/plans/cluster-license-and-auto-unseal-20261124.md §3, §7.3). The
// table is closed: every rejection path in this package maps to exactly one
// code, and pages, installers and recovery tooling branch on the code, never
// on the message text.
const (
	CodeEncodingInvalid     = "LICENSE_ENCODING_INVALID"
	CodeTooLarge            = "LICENSE_TOO_LARGE"
	CodeHeaderInvalid       = "LICENSE_HEADER_INVALID"
	CodeAlgUnsupported      = "LICENSE_ALG_UNSUPPORTED"
	CodeTypeMismatch        = "LICENSE_TYPE_MISMATCH"
	CodeKeyUnknown          = "LICENSE_KEY_UNKNOWN"
	CodeIssuerMismatch      = "LICENSE_ISSUER_MISMATCH"
	CodePayloadInvalid      = "LICENSE_PAYLOAD_INVALID"
	CodeSchemaUnsupported   = "LICENSE_SCHEMA_UNSUPPORTED"
	CodeFieldMissing        = "LICENSE_FIELD_MISSING"
	CodeFieldUnknown        = "LICENSE_FIELD_UNKNOWN"
	CodeFieldDuplicate      = "LICENSE_FIELD_DUPLICATE"
	CodeFieldFixed          = "LICENSE_FIELD_VALUE_FIXED"
	CodeIDInvalid           = "LICENSE_ID_INVALID"
	CodeClusterInvalid      = "LICENSE_CLUSTER_INVALID"
	CodeTimestampInvalid    = "LICENSE_TIMESTAMP_INVALID"
	CodeSignatureInvalid    = "LICENSE_SIGNATURE_INVALID"
	CodeMissing             = "LICENSE_MISSING"
	CodeClusterMismatch     = "LICENSE_CLUSTER_MISMATCH"
	CodeIdentityUnavailable = "IDENTITY_UNAVAILABLE"
)

// Error is a fixed-code license rejection. It implements error so Parse and
// Evaluate compose with ordinary error handling.
type Error struct {
	Code   string
	Detail string
}

func (e *Error) Error() string { return e.Code + ": " + e.Detail }

func errf(code, format string, a ...any) *Error {
	return &Error{Code: code, Detail: fmt.Sprintf(format, a...)}
}

// Status is the runtime license state reported by API, Worker and the page
// (plan §3.3). It is derived from live verification on every start and
// re-check, never persisted as authority and never mixed with user roles or
// capability health.
type Status string

const (
	StatusActive              Status = "ACTIVE"
	StatusMissing             Status = "MISSING"
	StatusInvalid             Status = "INVALID"
	StatusClusterMismatch     Status = "CLUSTER_MISMATCH"
	StatusIdentityUnavailable Status = "IDENTITY_UNAVAILABLE"
)
