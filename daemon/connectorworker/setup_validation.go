package connectorworker

import (
	"fmt"
	"math"
	"unicode/utf8"

	operator "zbot/daemon/server/apigen"
)

// SetupFieldError identifies an invalid setting without disclosing its value.
type SetupFieldError struct{ Path string }

func (e *SetupFieldError) Error() string { return "a declared setup field is missing or invalid" }
func (e *SetupFieldError) Unwrap() error { return ErrSetupInvalid }

func validFieldValidation(field setupField) bool {
	v := field.Validation
	if v == nil {
		return true
	}
	text := field.Kind == "text" || field.Kind == "url"
	integer := field.Kind == "integer"
	if !text && !integer || v.MinLength != nil && !text || v.MaxLength != nil && !text || v.Minimum != nil && !integer || v.Maximum != nil && !integer {
		return false
	}
	if v.MinLength != nil && (*v.MinLength < 1 || *v.MinLength > 4096) || v.MaxLength != nil && (*v.MaxLength < 1 || *v.MaxLength > 4096) || v.MinLength != nil && v.MaxLength != nil && *v.MinLength > *v.MaxLength {
		return false
	}
	const max = 9007199254740991
	if v.Minimum != nil && (*v.Minimum < -max || *v.Minimum > max) || v.Maximum != nil && (*v.Maximum < -max || *v.Maximum > max) || v.Minimum != nil && v.Maximum != nil && *v.Minimum > *v.Maximum {
		return false
	}
	if v.Choices == nil {
		return true
	}
	if len(*v.Choices) == 0 || len(*v.Choices) > 64 {
		return false
	}
	seen := map[any]bool{}
	for _, choice := range *v.Choices {
		value, ok := fieldChoice(field.Kind, choice)
		if !ok || !uxText(choice.Label, 120, false) || seen[value] || !validSetupValue(field.Kind, value) || !withinFieldBounds(v, value) {
			return false
		}
		seen[value] = true
	}
	return true
}
func fieldChoice(kind string, choice operator.ConnectorSetupChoice) (any, bool) {
	if kind == "integer" && choice.IntegerValue != nil && choice.TextValue == nil && math.Abs(float64(*choice.IntegerValue)) <= 9007199254740991 {
		return float64(*choice.IntegerValue), true
	}
	if (kind == "text" || kind == "url") && choice.TextValue != nil && choice.IntegerValue == nil {
		return *choice.TextValue, true
	}
	return nil, false
}
func withinFieldBounds(v *operator.ConnectorFieldValidation, value any) bool {
	switch data := value.(type) {
	case string:
		n := utf8.RuneCountInString(data)
		return (v.MinLength == nil || n >= *v.MinLength) && (v.MaxLength == nil || n <= *v.MaxLength)
	case float64:
		return (v.Minimum == nil || data >= float64(*v.Minimum)) && (v.Maximum == nil || data <= float64(*v.Maximum))
	default:
		return false
	}
}
func validFieldValue(field setupField, value any) bool {
	if !validSetupValue(field.Kind, value) {
		return false
	}
	v := field.Validation
	if v == nil {
		return true
	}
	if !withinFieldBounds(v, value) {
		return false
	}
	if v.Choices == nil {
		return true
	}
	for _, choice := range *v.Choices {
		candidate, ok := fieldChoice(field.Kind, choice)
		if ok && candidate == value {
			return true
		}
	}
	return false
}
func validateSettings(t setupTarget, values map[string]any) error {
	if values == nil {
		return ErrSetupInvalid
	}
	allowed := map[string]bool{}
	for _, field := range t.def.Fields {
		if field.Scope != t.scope || field.Kind == "secret_reference" {
			continue
		}
		value, exists := values[field.Key]
		if (!exists && flag(field.Required)) || (exists && !validFieldValue(field, value)) {
			return &SetupFieldError{Path: fmt.Sprintf("/values/%s", field.Key)}
		}
		allowed[field.Key] = true
	}
	for key := range values {
		if !allowed[key] {
			return &SetupFieldError{Path: "/values"}
		}
	}
	return nil
}
