package connectorworker

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"
)

var errInvalidJSON = errors.New("invalid JSON")

// checkFieldNames keeps struct fields case-sensitive. Map keys are operator IDs
// and remain opaque. encoding/json's default struct matching folds case.
func checkFieldNames(raw []byte, shape reflect.Type) bool {
	if shape == reflect.TypeFor[json.RawMessage]() {
		return true
	}
	switch shape.Kind() {
	case reflect.Pointer:
		return checkFieldNames(raw, shape.Elem())
	case reflect.Struct:
		var object map[string]json.RawMessage
		if json.Unmarshal(raw, &object) != nil {
			return false
		}
		fields := make(map[string]reflect.Type, shape.NumField())
		for field := range shape.Fields() {
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			if field.IsExported() && name != "" && name != "-" {
				fields[name] = field.Type
			}
		}
		for name, value := range object {
			field, ok := fields[name]
			if !ok || !checkFieldNames(value, field) {
				return false
			}
		}
	case reflect.Map:
		var object map[string]json.RawMessage
		if json.Unmarshal(raw, &object) != nil {
			return false
		}
		for _, value := range object {
			if !checkFieldNames(value, shape.Elem()) {
				return false
			}
		}
	case reflect.Slice:
		var array []json.RawMessage
		if json.Unmarshal(raw, &array) != nil {
			return false
		}
		for _, value := range array {
			if !checkFieldNames(value, shape.Elem()) {
				return false
			}
		}
	}
	return true
}

// checkJSON rejects duplicate members before encoding/json can discard them.
func checkJSON(raw []byte) error {
	return checkDocument(raw, false)
}

func checkDocument(raw []byte, rejectNull bool) error {
	if !utf8.Valid(raw) {
		return errInvalidJSON
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := checkValue(decoder, 0, rejectNull); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return errInvalidJSON
	}
	return nil
}

func checkValue(decoder *json.Decoder, depth int, rejectNull bool) error {
	if depth == 24 {
		return errInvalidJSON
	}
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	if rejectNull && token == nil {
		return errInvalidJSON
	}
	delimiter, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	if delimiter != '{' && delimiter != '[' {
		return errInvalidJSON
	}
	seen := make(map[string]bool)
	for decoder.More() {
		if delimiter == '{' {
			token, err := decoder.Token()
			if err != nil {
				return err
			}
			name, ok := token.(string)
			if !ok || seen[name] {
				return errInvalidJSON
			}
			seen[name] = true
		}
		if err := checkValue(decoder, depth+1, rejectNull); err != nil {
			return err
		}
	}
	_, err = decoder.Token()
	return err
}
