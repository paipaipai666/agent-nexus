package tools

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
)

func ValidateSchema(schema map[string]any, value any) error {
	if schema == nil {
		return nil
	}
	expectedType, _ := schema["type"].(string)
	if expectedType != "" {
		if err := checkType(expectedType, value); err != nil {
			return err
		}
	}
	object, isObject := value.(map[string]any)
	if isObject {
		if required, ok := schema["required"].([]any); ok {
			for _, item := range required {
				name, _ := item.(string)
				if _, exists := object[name]; !exists {
					return fmt.Errorf("'%s' is a required property", name)
				}
			}
		}
		if properties, ok := schema["properties"].(map[string]any); ok {
			for name, property := range properties {
				item, exists := object[name]
				if !exists {
					continue
				}
				propertySchema, ok := property.(map[string]any)
				if !ok {
					continue
				}
				if err := ValidateSchema(propertySchema, item); err != nil {
					return fmt.Errorf("%s: %w", name, err)
				}
			}
		}
	}
	if array, ok := value.([]any); ok {
		if minItems, ok := numberValue(schema["minItems"]); ok && float64(len(array)) < minItems {
			return fmt.Errorf("array is too short")
		}
		if maxItems, ok := numberValue(schema["maxItems"]); ok && float64(len(array)) > maxItems {
			return fmt.Errorf("array is too long")
		}
		if items, ok := schema["items"].(map[string]any); ok {
			for index, item := range array {
				if err := ValidateSchema(items, item); err != nil {
					return fmt.Errorf("[%d]: %w", index, err)
				}
			}
		}
	}
	if text, ok := value.(string); ok {
		if minLength, ok := numberValue(schema["minLength"]); ok && float64(len([]rune(text))) < minLength {
			return fmt.Errorf("string is too short")
		}
		if maxLength, ok := numberValue(schema["maxLength"]); ok && float64(len([]rune(text))) > maxLength {
			return fmt.Errorf("string is too long")
		}
	}
	if enum, ok := schema["enum"].([]any); ok {
		matched := false
		for _, candidate := range enum {
			if reflect.DeepEqual(normalizeValue(candidate), normalizeValue(value)) {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("%v is not one of %v", value, enum)
		}
	}
	if number, ok := numberValue(value); ok {
		if minimum, hasMinimum := numberValue(schema["minimum"]); hasMinimum && number < minimum {
			return fmt.Errorf("%v is less than the minimum of %v", number, minimum)
		}
		if maximum, hasMaximum := numberValue(schema["maximum"]); hasMaximum && number > maximum {
			return fmt.Errorf("%v is greater than the maximum of %v", number, maximum)
		}
	}
	return nil
}

func checkType(expected string, value any) error {
	switch expected {
	case "object":
		if _, ok := value.(map[string]any); !ok {
			return fmt.Errorf("%v is not of type 'object'", value)
		}
	case "array":
		if _, ok := value.([]any); !ok {
			return fmt.Errorf("%v is not of type 'array'", value)
		}
	case "string":
		if _, ok := value.(string); !ok {
			return fmt.Errorf("%v is not of type 'string'", value)
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("%v is not of type 'boolean'", value)
		}
	case "integer":
		number, ok := numberValue(value)
		if !ok || math.Trunc(number) != number {
			return fmt.Errorf("%v is not of type 'integer'", value)
		}
	case "number":
		if _, ok := numberValue(value); !ok {
			return fmt.Errorf("%v is not of type 'number'", value)
		}
	case "null":
		if value != nil {
			return fmt.Errorf("%v is not of type 'null'", value)
		}
	}
	return nil
}

func numberValue(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		parsed, err := v.Float64()
		return parsed, err == nil
	default:
		return 0, false
	}
}

func normalizeValue(value any) any {
	raw, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var normalized any
	if err := json.Unmarshal(raw, &normalized); err != nil {
		return value
	}
	return normalized
}
