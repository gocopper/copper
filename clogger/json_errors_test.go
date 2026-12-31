package clogger_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/gocopper/copper/cerrors"
	"github.com/gocopper/copper/clifecycle"
	"github.com/gocopper/copper/clogger"
	"github.com/stretchr/testify/assert"
)

func newJSONLogger(buf *bytes.Buffer) clogger.Logger {
	return clogger.NewWithWriters(buf, buf, clogger.FormatJSON, []string{"email"}, nil, nil)
}

func taggedErr() error {
	return cerrors.New(errors.New("no rows"), "failed to get launch", map[string]any{
		"user_email": "a@example.com",
		"nested":     []error{errors.New("nested error")},
	})
}

func TestLogger_JSON_LifecyclePanic(t *testing.T) {
	t.Parallel()

	var (
		buf    bytes.Buffer
		logger = newJSONLogger(&buf)
		lc     = clifecycle.New(logger)
	)

	lc.Go(func(context.Context) { panic(errors.New("background fuel missing")) })
	lc.Stop(clogger.NewNoop())

	assert.Contains(t, buf.String(), `"error":"background fuel missing"`)
}

func TestLogger_JSON_WrappedError(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer

	newJSONLogger(&buf).Error("x", fmt.Errorf("while launching: %w", taggedErr()))

	assert.Contains(t, buf.String(), `"error":"while launching: failed to get launch because\n> no rows"`)
	assert.Contains(t, buf.String(), "nested error")
}

func TestLogger_JSON_ErrorTag(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer

	newJSONLogger(&buf).WithTags(map[string]any{"cause": errors.New("tag error")}).Info("x")

	assert.Contains(t, buf.String(), `"cause":"tag error"`)
}

func TestLogger_JSON_ErrorRedaction(t *testing.T) {
	t.Parallel()

	var (
		buf     bytes.Buffer
		logger  = newJSONLogger(&buf)
		wrapped = fmt.Errorf("outer: %w", taggedErr())
	)

	for _, err := range []error{
		wrapped,
		cerrors.WithTags(wrapped, nil),
		errors.Join(wrapped, taggedErr()),
		fmt.Errorf("%v: %w", taggedErr(), taggedErr()),
		fmt.Errorf("%q: %w", taggedErr(), taggedErr()),
		cerrors.New(wrapped, "top", map[string]any{"cause": wrapped}),
	} {
		logger.Error("x", err)
		logger.WithTags(map[string]any{"cause": err, "list": []any{err}}).Info("x")
	}

	assert.Contains(t, buf.String(), "outer: failed to get launch")
	assert.Contains(t, buf.String(), `"user_email":"redacted"`)
	assert.NotContains(t, buf.String(), "a@example.com")
}
