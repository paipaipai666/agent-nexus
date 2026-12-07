package config

import (
	"reflect"
	"strconv"
	"strings"
)

func coerceScalars(data map[string]any, target reflect.Type) {
	for target.Kind() == reflect.Pointer {
		target = target.Elem()
	}
	if target.Kind() != reflect.Struct {
		return
	}
	for key, value := range data {
		field, ok := structFieldByTag(target, key)
		if !ok {
			continue
		}
		data[key] = coerceValue(value, field.Type)
	}
}

func coerceValue(value any, target reflect.Type) any {
	for target.Kind() == reflect.Pointer {
		target = target.Elem()
	}
	if text, ok := value.(string); ok {
		trimmed := strings.TrimSpace(text)
		switch target.Kind() {
		case reflect.Bool:
			if parsed, ok := parseBool(trimmed); ok {
				return parsed
			}
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			if parsed, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
				return parsed
			}
		case reflect.Float32, reflect.Float64:
			if parsed, err := strconv.ParseFloat(trimmed, 64); err == nil {
				return parsed
			}
		}
	}
	switch target.Kind() {
	case reflect.Map:
		if object, ok := value.(map[string]any); ok {
			coerceScalars(object, target)
		}
	case reflect.Slice:
		if items, ok := value.([]any); ok {
			for index := range items {
				items[index] = coerceValue(items[index], target.Elem())
			}
		}
	case reflect.Struct:
		if object, ok := value.(map[string]any); ok {
			coerceScalars(object, target)
		}
	}
	return value
}

func structFieldByTag(target reflect.Type, tag string) (reflect.StructField, bool) {
	for index := 0; index < target.NumField(); index++ {
		field := target.Field(index)
		name := strings.Split(field.Tag.Get("yaml"), ",")[0]
		if name == tag || (name == "" && strings.EqualFold(field.Name, tag)) {
			return field, true
		}
	}
	return reflect.StructField{}, false
}
