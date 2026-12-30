package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"go.laravel.com/validation"
	"go.laravel.com/web"
)

// bindJSON reads a request body and binds it through Laravel's request
// binding. Handlers historically decoded JSON regardless of Content-Type and
// with no framework-level body cap, so this prepares a fresh Laravel request
// with the original fields (including PathValue and context) and the legacy
// per-handler byte limit (0 means unbounded). An empty or whitespace-only body
// returns io.EOF, the error encoding/json's Decoder returned.
func bindJSON(r *web.Request, limit int64, dst any) error {
	fresh, truncated, err := preparedJSONRequest(r, limit, dst)
	if err != nil {
		return err
	}
	return normalizeBindError(fresh.BindInto(dst), truncated)
}

// validateJSON binds like bindJSON and then runs Laravel validation rules
// against the bound request.
func validateJSON(r *web.Request, limit int64, dst any, fields ...validation.FieldRules) error {
	fresh, truncated, err := preparedJSONRequest(r, limit, dst)
	if err != nil {
		return err
	}
	return normalizeBindError(fresh.ValidateInto(dst, fields...), truncated)
}

func preparedJSONRequest(r *web.Request, limit int64, dst any) (*web.Request, bool, error) {
	raw, truncated, err := readJSONBody(r, limit)
	if err != nil {
		return nil, false, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, false, io.EOF
	}
	if trimmed[0] != '{' && trimmed[0] != 'n' {
		return nil, false, &json.UnmarshalTypeError{Value: jsonValueKind(trimmed[0]), Type: reflect.TypeOf(dst).Elem()}
	}

	cloned := r.Request.Clone(r.Context())
	cloned.Body = io.NopCloser(bytes.NewReader(raw))
	cloned.ContentLength = int64(len(raw))
	cloned.Header = r.Header.Clone()
	cloned.Header.Set("Content-Type", "application/json")

	fresh := web.NewRequest(cloned)
	fresh.SetLimits(web.Limits{Body: web.NoLimit, Uploads: web.NoLimit, Fields: web.NoLimit, Files: web.NoLimit})
	return fresh, truncated, nil
}

func readJSONBody(r *web.Request, limit int64) ([]byte, bool, error) {
	if r.Body == nil || r.Body == http.NoBody {
		return nil, false, nil
	}
	if limit <= 0 {
		raw, err := io.ReadAll(r.Body)
		return raw, false, err
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(raw)) > limit {
		return raw[:limit], true, nil
	}
	return raw, false, nil
}

func jsonValueKind(first byte) string {
	switch first {
	case '[':
		return "array"
	case '"':
		return "string"
	case 't', 'f':
		return "bool"
	case 'n':
		return "null"
	default:
		return "number"
	}
}

// normalizeBindError keeps Laravel's binding/validation errors, and maps a
// body truncated at the handler's legacy limit (or an incomplete JSON body)
// to io.ErrUnexpectedEOF, the error JSON decoding used to report.
func normalizeBindError(err error, truncated bool) error {
	if err == nil {
		return nil
	}
	var invalid *web.InputError
	if errors.As(err, &invalid) {
		return err
	}
	var webErr *web.Error
	if errors.As(err, &webErr) {
		if truncated {
			return io.ErrUnexpectedEOF
		}
		if underlying := errors.Unwrap(webErr); underlying != nil && strings.Contains(underlying.Error(), "unexpected EOF") {
			return io.ErrUnexpectedEOF
		}
	}
	return err
}

// nonEmptyStringRule rejects only the empty string. It preserves handlers
// whose "required" check was `value == ""` (whitespace was accepted).
type nonEmptyStringRule struct {
	message string
}

func (r nonEmptyStringRule) Implicit() bool { return true }

func (r nonEmptyStringRule) Validate(_ context.Context, f validation.Field) error {
	if text, ok := f.Value.(string); ok && text != "" {
		return nil
	}
	return f.Fail(r.message)
}

// allowedStringsRule requires a string field to be one of allowed, optionally
// accepting the empty string. Unlike Laravel's In/Required rules it does not
// treat whitespace as empty, matching the handlers' exact comparisons.
type allowedStringsRule struct {
	message    string
	allowed    []string
	allowEmpty bool
}

func (r allowedStringsRule) Implicit() bool { return true }

func (r allowedStringsRule) Validate(_ context.Context, f validation.Field) error {
	text, ok := f.Value.(string)
	if ok && ((r.allowEmpty && text == "") || slices.Contains(r.allowed, text)) {
		return nil
	}
	return f.Fail(r.message)
}

// hunkQuestionRule requires a non-blank question or body, mirroring the
// handler's question-then-body fallback.
type hunkQuestionRule struct{}

func (hunkQuestionRule) Implicit() bool { return true }

func (hunkQuestionRule) Validate(_ context.Context, f validation.Field) error {
	if text, ok := f.Value.(string); ok && strings.TrimSpace(text) != "" {
		return nil
	}
	if body, ok := f.Other("body").Value.(string); ok && strings.TrimSpace(body) != "" {
		return nil
	}
	return f.Fail("question is required")
}

// unknownModelSettingsFieldsRule reproduces encoding/json's
// DisallowUnknownFields for config.ModelSettings, which Laravel's binder
// intentionally ignores.
type unknownModelSettingsFieldsRule struct{}

func (unknownModelSettingsFieldsRule) Implicit() bool { return true }

func (unknownModelSettingsFieldsRule) Validate(_ context.Context, f validation.Field) error {
	if key := firstUnknownModelSettingsField(f.Input()); key != "" {
		return f.Fail(fmt.Sprintf("json: unknown field %q", key))
	}
	return nil
}

var (
	modelSettingsFields = map[string]bool{
		"defaultProvider": true,
		"defaultModel":    true,
		"defaultEffort":   true,
		"steps":           true,
		"providers":       true,
	}
	modelStepFields = map[string]bool{
		"provider": true,
		"model":    true,
		"effort":   true,
		"disabled": true,
	}
	providerModelsFields = map[string]bool{
		"model":  true,
		"effort": true,
		"steps":  true,
	}
	providerStepFields = map[string]bool{
		"model":  true,
		"effort": true,
	}
)

func firstUnknownKey(object map[string]any, allowed map[string]bool) string {
	for _, key := range slices.Sorted(maps.Keys(object)) {
		if !allowed[key] {
			return key
		}
	}
	return ""
}

func firstUnknownModelSettingsField(input map[string]any) string {
	if input == nil {
		return ""
	}
	if key := firstUnknownKey(input, modelSettingsFields); key != "" {
		return key
	}
	if steps, ok := input["steps"].(map[string]any); ok {
		for _, name := range slices.Sorted(maps.Keys(steps)) {
			if step, ok := steps[name].(map[string]any); ok {
				if key := firstUnknownKey(step, modelStepFields); key != "" {
					return key
				}
			}
		}
	}
	if providers, ok := input["providers"].(map[string]any); ok {
		for _, id := range slices.Sorted(maps.Keys(providers)) {
			provider, ok := providers[id].(map[string]any)
			if !ok {
				continue
			}
			if key := firstUnknownKey(provider, providerModelsFields); key != "" {
				return key
			}
			if steps, ok := provider["steps"].(map[string]any); ok {
				for _, name := range slices.Sorted(maps.Keys(steps)) {
					if step, ok := steps[name].(map[string]any); ok {
						if key := firstUnknownKey(step, providerStepFields); key != "" {
							return key
						}
					}
				}
			}
		}
	}
	return ""
}

// validateBoundForm runs Laravel validation against an already-bound form
// and returns its first failure as an ordinary error, preserving the
// handlers' single-message responses.
func validateBoundForm(ctx context.Context, form any, fields ...validation.FieldRules) error {
	failure, err := validateBoundFields(ctx, form, fields...)
	if err != nil || failure == nil {
		return err
	}
	if len(failure.Messages) == 0 {
		return nil
	}
	return errors.New(failure.Messages[0])
}

// validateBoundFields runs Laravel validation against an already-bound form
// and returns its first failing field, for handlers that choose status/code
// from the field or message.
func validateBoundFields(ctx context.Context, form any, fields ...validation.FieldRules) (*validation.FieldError, error) {
	failed, err := (validation.Validator{}).Validate(ctx, validation.Input{Target: form, Fields: fields})
	if err != nil || len(failed) == 0 {
		return nil, err
	}
	first := failed[0]
	return &first, nil
}

// requiredValueRule treats nil (a missing/null pointer field) as missing,
// while a present zero/empty value passes, preserving pointer-presence checks.
type requiredValueRule struct {
	message string
}

func (requiredValueRule) Implicit() bool { return true }

func (r requiredValueRule) Validate(_ context.Context, f validation.Field) error {
	if f.Value == nil {
		return f.Fail(r.message)
	}
	return nil
}

type nonNegativeIntRule struct {
	message string
}

func (nonNegativeIntRule) Implicit() bool { return true }

func (r nonNegativeIntRule) Validate(_ context.Context, f validation.Field) error {
	if f.Value == nil {
		return nil
	}
	value := reflect.ValueOf(f.Value)
	if value.CanInt() && value.Int() < 0 {
		return f.Fail(r.message)
	}
	return nil
}

type intRangeRule struct {
	min, max int64
	message  string
}

func (intRangeRule) Implicit() bool { return true }

func (r intRangeRule) Validate(_ context.Context, f validation.Field) error {
	if f.Value == nil {
		return nil
	}
	value := reflect.ValueOf(f.Value)
	if value.CanInt() {
		n := value.Int()
		if n < r.min || n > r.max {
			return f.Fail(r.message)
		}
	}
	return nil
}

type maxRunesRule struct {
	max     int
	message string
}

func (maxRunesRule) Implicit() bool { return true }

func (r maxRunesRule) Validate(_ context.Context, f validation.Field) error {
	text, ok := f.Value.(string)
	if ok && utf8.RuneCountInString(text) > r.max {
		return f.Fail(r.message)
	}
	return nil
}

type requiredRegexRule struct {
	pattern *regexp.Regexp
	message string
}

func (requiredRegexRule) Implicit() bool { return true }

func (r requiredRegexRule) Validate(_ context.Context, f validation.Field) error {
	if text, ok := f.Value.(string); !ok || !r.pattern.MatchString(text) {
		return f.Fail(r.message)
	}
	return nil
}
