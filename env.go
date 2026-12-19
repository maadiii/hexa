package hexa

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Env reads typed values from environment variables. It doesn't stop at the
// first problem: it collects them all, so a misconfigured service reports
// everthin that's wrong in one go.
type Env struct {
	lookup   func(key string) (string, bool)
	problems []string
}

// New returns an Env that reads variables with lookup, which si os.LookupEnv
// in a real service. Tests pass a function backed by a map.
func NewEnv(lookup func(key string) (string, bool)) *Env {
	return &Env{lookup: lookup}
}

// String returns the variable's value.
func (e *Env) String(key string) string {
	v, ok := e.get(key)
	if !ok {
		e.invalid(key, "not set")
	}

	return v
}

// OneOf returns the variable's value
// problem if the value isn't one of allowed.
func (e *Env) OneOf(key string, allowed ...string) string {
	v := e.String(key)
	if !slices.Contains(allowed, v) {
		e.invalid(key, fmt.Sprintf("%q is not one of %s", v, strings.Join(allowed, ", ")))
	}

	return v
}

// Parse returns the variable converted by parse. A
// value that doesn't parse is recorded as a problem.
func (e *Env) Parse[T any](key string, parse func(string) (T, error)) T {
	var zero T
	v, ok := e.get(key)
	if !ok {
		e.invalid(key, "not set")

		return zero
	}

	x, err := parse(v)
	if err != nil {
		e.invalid(key, fmt.Sprintf("invalid value %q", v))

		return zero
	}

	return x
}

// Int returns the variable as a whole number.
func (e *Env) Int(key string) int {
	return e.Parse(key, strconv.Atoi)
}

// Duration returns the variable as a duration such as 5s or 1m30s.
func (e *Env) Duration(key string) time.Duration {
	return e.Parse(key, time.ParseDuration)
}

func (e *Env) get(key string) (string, bool) {
	v, _ := e.lookup(key)
	v = strings.TrimSpace(v)

	return v, v != ""
}

// Err returns nil if every variables be valid. Otherwise it returns a single
// error that lists every problem, one per line.
func (e *Env) Err() error {
	if len(e.problems) == 0 {
		return nil
	}

	return fmt.Errorf("invalid configuration:\n %s", strings.Join(e.problems, "\n"))
}

// invalid records problems with variables.
func (e *Env) invalid(key, problem string) {
	e.problems = append(e.problems, key+": "+problem)
}
