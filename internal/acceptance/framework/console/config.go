// Package console provides framework-independent console presentation
// of structured acceptance lifecycle events.
package console

import (
	"errors"
	"io"
	"reflect"
)

// ErrInvalidConfig identifies invalid console configuration.
var ErrInvalidConfig = errors.New("invalid console configuration")

// Config declares console presentation dependencies.
type Config struct {
	// Output is a caller-owned diagnostic output stream.
	Output io.Writer
}

func (c Config) validate() error {
	if c.Output == nil {
		return ErrInvalidConfig
	}

	value := reflect.ValueOf(c.Output)

	switch value.Kind() {
	case reflect.Chan,
		reflect.Func,
		reflect.Interface,
		reflect.Map,
		reflect.Pointer,
		reflect.Slice:
		if value.IsNil() {
			return ErrInvalidConfig
		}
	}

	return nil
}
