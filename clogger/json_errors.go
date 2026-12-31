package clogger

import (
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/gocopper/copper/cerrors"
)

// errorText returns the full message of err's chain without any cerrors tags. Tags are logged
// (and redacted) separately, so they must not be part of the text.
func errorText(err error) string {
	if isNilPointer(err) {
		return "<nil>"
	}

	if cerr, ok := asCopperError(err); ok {
		if cerr.Cause == nil {
			return cerr.Message
		}

		// cerrors.WithTags copies the wrapper's text, cause and its tags included, into Message.
		return stripCauses(cerr.Message, cerr.Cause) + " because\n> " + errorText(cerr.Cause)
	}

	switch wrapper := err.(type) { //nolint:errorlint
	case interface{ Unwrap() error }:
		if cause := wrapper.Unwrap(); cause != nil {
			return wrapperText(err.Error(), cause)
		}
	case interface{ Unwrap() []error }:
		return wrapperText(err.Error(), wrapper.Unwrap()...)
	}

	return err.Error()
}

// stripCauses replaces the text of each cause found in text with its tag-free version.
func stripCauses(text string, causes ...error) string {
	for _, cause := range causes {
		if cause == nil || isNilPointer(cause) {
			continue
		}

		if full, stripped := cause.Error(), errorText(cause); full != stripped {
			text = strings.ReplaceAll(text, full, stripped)
		}
	}

	return text
}

// wrapperText returns the text of an error, not created by cerrors, that wraps other errors.
func wrapperText(text string, causes ...error) string {
	// Longest first, so that one cause's text being part of another's doesn't break the match.
	sorted := make([]error, 0, len(causes))
	for _, cause := range causes {
		if cause != nil && !isNilPointer(cause) {
			sorted = append(sorted, cause)
		}
	}

	sort.SliceStable(sorted, func(i, j int) bool { return len(sorted[i].Error()) > len(sorted[j].Error()) })

	var (
		stripped  = make([]string, 0, len(sorted))
		missing   []string
		hasCopper bool
	)

	for _, cause := range sorted {
		var (
			full, short = cause.Error(), errorText(cause)
			cerr        cerrors.Error
		)

		stripped = append(stripped, short)
		hasCopper = hasCopper || errors.As(cause, &cerr)

		switch {
		case full == short:
		case strings.Contains(text, full):
			text = strings.ReplaceAll(text, full, short)
		case !strings.Contains(text, short):
			missing = append(missing, short)
		}
	}

	// Tags left outside the causes' own text were printed some other way (%v or %q, say). Drop
	// the wrapper's text rather than risk logging a redacted value.
	rest := text
	for _, short := range stripped {
		rest = strings.ReplaceAll(rest, short, "")
	}

	if hasCopper && printedTags.MatchString(rest) {
		return strings.Join(stripped, " because\n> ")
	}

	return strings.Join(append([]string{text}, missing...), " because\n> ")
}

// printedTags matches the way cerrors.Error prints its tags.
var printedTags = regexp.MustCompile(` where [^\s=]+=`)

// jsonTags returns a copy of tags in which errors, at any depth, are replaced by values that
// keep their messages when encoded as JSON.
func jsonTags(tags map[string]any) map[string]any {
	out := make(map[string]any, len(tags))

	for k, v := range tags {
		out[k] = jsonValue(v, 0)
	}

	return out
}

func jsonValue(v any, depth int) any {
	const maxDepth = 32 // guards against self-referencing tags; the encoder reports those

	if v == nil || depth > maxDepth {
		return v
	}

	if _, ok := v.(json.Marshaler); ok {
		return v
	}

	if err, ok := v.(error); ok {
		if isNilPointer(err) {
			return nil
		}

		// cerrors errors keep the shape that encoding the struct gives them
		if cerr, ok := asCopperError(err); ok {
			var tags map[string]any
			if cerr.Tags != nil {
				tags = jsonValue(cerr.Tags, depth+1).(map[string]any) //nolint:forcetypeassert
			}

			return map[string]any{
				"Message": stripCauses(cerr.Message, cerr.Cause),
				"Tags":    tags,
				"Cause":   jsonValue(cerr.Cause, depth+1),
			}
		}

		if tags := cerrors.Tags(err); len(tags) > 0 {
			return map[string]any{
				"Message": errorText(err),
				"Tags":    jsonValue(tags, depth+1),
			}
		}

		return errorText(err)
	}

	if m, ok := v.(map[string]any); ok {
		out := make(map[string]any, len(m))
		for k, item := range m {
			out[k] = jsonValue(item, depth+1)
		}

		return out
	}

	rv := reflect.ValueOf(v)

	switch {
	case rv.Kind() == reflect.Slice && rv.Type().Elem().Kind() == reflect.Interface && !rv.IsNil():
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = jsonValue(rv.Index(i).Interface(), depth+1)
		}

		return out
	case rv.Kind() == reflect.Map && rv.Type().Elem().Kind() == reflect.Interface &&
		rv.Type().Key().Kind() == reflect.String && !rv.IsNil():
		out := make(map[string]any, rv.Len())
		for iter := rv.MapRange(); iter.Next(); {
			out[iter.Key().String()] = jsonValue(iter.Value().Interface(), depth+1)
		}

		return out
	}

	return v
}

func asCopperError(err error) (cerrors.Error, bool) {
	switch e := err.(type) { //nolint:errorlint
	case cerrors.Error:
		return e, true
	case *cerrors.Error:
		if e != nil {
			return *e, true
		}
	}

	return cerrors.Error{}, false
}

func isNilPointer(v any) bool {
	rv := reflect.ValueOf(v)

	return rv.Kind() == reflect.Ptr && rv.IsNil()
}
