package httpapi

import "github.com/go-playground/validator/v10"

var requestValidator = validator.New()

func validateDTO(v any) bool {
	return requestValidator.Struct(v) == nil
}
