// Package apimsg makes errors whose text the web UI translates. The API
// sends their key and parameters next to the English text: the UI shows
// the text of apiError.<key> in its catalogs, filled with the parameters,
// and the English text when it does not know the key.
package apimsg

import (
	"errors"
	"fmt"
	"strings"
)

// Error is an error for the person using the API.
type Error struct {
	// Key names the text in the UI's catalogs, under apiError.
	Key string
	// Params fill the {name} placeholders of the text.
	Params map[string]any
	text   string
}

// New returns an error with an English text whose {name} placeholders are
// filled by params, given as name and value pairs.
func New(key, text string, params ...any) *Error {
	e := &Error{Key: key, text: text}
	if len(params) > 0 {
		e.Params = make(map[string]any, len(params)/2)
		for i := 0; i+1 < len(params); i += 2 {
			e.Params[params[i].(string)] = params[i+1]
		}
	}
	return e
}

// Error returns the English text, filled in.
func (e *Error) Error() string {
	s := e.text
	for k, v := range e.Params {
		s = strings.ReplaceAll(s, "{"+k+"}", fmt.Sprint(v))
	}
	return s
}

// From returns the Error in err's chain, or nil.
func From(err error) *Error {
	e, _ := errors.AsType[*Error](err)
	return e
}

// With returns a copy of e with more params, such as the field a value
// belongs to.
func (e *Error) With(params ...any) *Error {
	c := New(e.Key, e.text, params...)
	for k, v := range e.Params {
		if _, ok := c.Params[k]; !ok {
			c.Params[k] = v
		}
	}
	return c
}
