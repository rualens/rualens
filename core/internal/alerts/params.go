package alerts

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// thresholds is implemented by the params struct of an alert type.
type thresholds interface {
	validate() error
}

// decodeParams decodes raw over the defaults in def, rejecting unknown fields,
// and validates the result. Fields missing from raw keep their default.
func decodeParams[P thresholds](raw json.RawMessage, def P) (P, error) {
	p := def
	if len(bytes.TrimSpace(raw)) > 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&p); err != nil {
			return def, err
		}
	}
	if err := p.validate(); err != nil {
		return def, err
	}
	return p, nil
}

// validateParams implements Evaluator.ValidateParams for a params type.
func validateParams[P thresholds](raw json.RawMessage, def P) (json.RawMessage, error) {
	p, err := decodeParams(raw, def)
	if err != nil {
		return nil, err
	}
	return json.Marshal(p)
}

// mustMarshal encodes default params, which cannot fail.
func mustMarshal(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// between checks that v is within [lo, hi].
func between(name string, v, lo, hi int) error {
	if v < lo || v > hi {
		return fmt.Errorf("%s must be between %d and %d", name, lo, hi)
	}
	return nil
}
