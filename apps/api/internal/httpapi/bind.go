package httpapi

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"reflect"
	"strings"

	"github.com/go-playground/form/v4"
	"github.com/go-playground/validator/v10"
	"github.com/labstack/echo/v5"
	"gopkg.in/yaml.v3"
)

const maxAPIBodyBytes = 1 << 20

var errAPIBodyTooLarge = NewError(http.StatusRequestEntityTooLarge, 41300, "request body exceeds 1 MiB")

var forms = func() *form.Decoder {
	decoder := form.NewDecoder()
	decoder.SetTagName("json")
	return decoder
}()

func BindQuery(c *echo.Context, dst any) error {
	if err := forms.Decode(dst, c.QueryParams()); err != nil {
		return ErrBadRequest.WithMessage("invalid request encoding").WithCause(err)
	}
	return c.Validate(dst)
}

// BindBody reads body fields only. Query parameters must never supply values
// for a login or mutation, including form-encoded requests.
func BindBody(c *echo.Context, dst any) error {
	request := c.Request()
	if request.ContentLength > maxAPIBodyBytes {
		return errAPIBodyTooLarge
	}
	mediaType, _, _ := mime.ParseMediaType(request.Header.Get(echo.HeaderContentType))
	var decode func([]byte, any) error
	switch mediaType {
	case echo.MIMEApplicationJSON:
		decode = json.Unmarshal
	case echo.MIMEApplicationXML, echo.MIMETextXML:
		decode = xml.Unmarshal
	case "application/yaml", "application/x-yaml", "text/yaml":
		decode = yaml.Unmarshal
	case echo.MIMEApplicationForm:
		decode = func(data []byte, target any) error {
			values, err := url.ParseQuery(string(data))
			if err != nil {
				return err
			}
			return forms.Decode(target, values)
		}
	default:
		return ErrBadRequest.WithMessage("invalid request encoding")
	}

	body := http.MaxBytesReader(c.Response(), request.Body, maxAPIBodyBytes)
	data, err := io.ReadAll(body)
	if err != nil {
		var sizeError *http.MaxBytesError
		if errors.As(err, &sizeError) {
			return errAPIBodyTooLarge
		}
		return ErrBadRequest.WithMessage("invalid request encoding").WithCause(err)
	}
	if len(data) != 0 {
		if err := decode(data, dst); err != nil {
			return ErrBadRequest.WithMessage("invalid request encoding").WithCause(err)
		}
	}
	return c.Validate(dst)
}

type fieldError struct {
	Field   string `json:"field"`
	Rule    string `json:"rule"`
	Param   string `json:"param,omitempty"`
	Message string `json:"message"`
}

type requestValidator struct{ validator *validator.Validate }

func NewValidator() echo.Validator {
	v := validator.New()
	v.RegisterTagNameFunc(func(field reflect.StructField) string {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			return field.Name
		}
		return name
	})
	return requestValidator{validator: v}
}

func (v requestValidator) Validate(value any) error {
	err := v.validator.Struct(value)
	if err == nil {
		return nil
	}
	var fields validator.ValidationErrors
	if !errors.As(err, &fields) {
		return ErrInternal.WithCause(err)
	}
	details := make([]fieldError, 0, len(fields))
	for _, field := range fields {
		details = append(details, fieldError{field.Field(), field.Tag(), field.Param(), validationMessage(field)})
	}
	validation := NewError(422, 42200, "validation failed")
	validation.body.Data = details
	return validation
}

func validationMessage(field validator.FieldError) string {
	switch field.Tag() {
	case "required":
		return "is required"
	case "min", "max":
		prefix := "must be at least "
		if field.Tag() == "max" {
			prefix = "must be at most "
		}
		message := prefix + field.Param()
		if kind := field.Kind(); kind < reflect.Int || kind > reflect.Float64 {
			message += " characters"
		}
		return message
	case "oneof":
		return "must be one of: " + field.Param()
	default:
		return "failed on '" + field.Tag() + "' validation"
	}
}
