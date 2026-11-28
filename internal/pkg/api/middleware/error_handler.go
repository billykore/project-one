// Package middleware provides Echo middleware for authorization and error handling.
package middleware

import (
	"errors"
	"runtime/debug"
	"strings"

	"github.com/billykore/project-one/internal/pkg/api/dto"
	"github.com/billykore/project-one/internal/pkg/ports"
	"github.com/billykore/project-one/internal/pkg/problem"
	"github.com/go-playground/validator/v10"
	"github.com/labstack/echo/v4"
)

// ErrorHandler returns an echo.HTTPErrorHandler that maps domain errors to RFC 9457 Problem Details responses.
// Set via e.HTTPErrorHandler = ErrorHandler(log, errorTypeBaseURL, isProduction) in main.go.
//
// ponytail: no middleware wrapper needed. Echo passes errors directly to HTTPErrorHandler.
// Handler return nil → Echo never calls this. Return error → this formats and writes the response.
func ErrorHandler(log ports.Logger, errorTypeBaseURL string, withStackTrace bool) func(err error, c echo.Context) {
	// ponytail: normalize base URL once at construction time.
	if errorTypeBaseURL == "" {
		errorTypeBaseURL = "http://localhost:8080/errors"
	}
	// Ensure trailing slash for clean concatenation.
	if errorTypeBaseURL[len(errorTypeBaseURL)-1] != '/' {
		errorTypeBaseURL += "/"
	}

	return func(err error, c echo.Context) {
		if c.Response().Committed {
			// Response already written — handler bug. Log and do nothing.
			log.Warn(c.Request().Context(), "error after response committed, cannot write error body",
				"error", err.Error(),
				"path", logPath(c),
			)
			return
		}

		mapping := LookupError(err)
		status := StatusForError(err)
		code := mapping.Code

		// validation errors always map to 400 regardless of sentinel matching.
		var validationErrs validator.ValidationErrors
		var hasValidationErrs bool
		if validationErrs, hasValidationErrs = errors.AsType[validator.ValidationErrors](err); hasValidationErrs {
			code = problem.CodeInvalidArgument
			mapping.Title = "Bad Request"
			mapping.Detail = "Invalid request"
		}

		requestID := c.Response().Header().Get(echo.HeaderXRequestID)

		// Construct RFC 9457 type URI from configurable base + mapping slug.
		typeURI := "about:blank"
		if mapping.TypeSlug != "" {
			typeURI = errorTypeBaseURL + mapping.TypeSlug
		}

		body := dto.ProblemDetail{
			Type:      typeURI,
			Title:     mapping.Title,
			Status:    status,
			Detail:    mapping.Detail,
			Instance:  c.Request().URL.Path,
			Code:      code,
			RequestID: requestID,
			Errors:    validationErrors(validationErrs),
		}

		// Log the error with structured fields.
		logFields := []any{
			"request_id", requestID,
			"method", c.Request().Method,
			"path", logPath(c),
			"status", status,
			"error_code", code,
		}

		// ponytail: extract username for log; never expose in error response.
		if !isPrivateLogPath(c.Request().URL.Path) {
			if username, ok := c.Get("username").(string); ok && username != "" {
				logFields = append(logFields, "user", username)
			} else {
				logFields = append(logFields, "user", "anonymous")
			}
		}

		if withStackTrace {
			logFields = append(logFields, "stack_trace", string(debug.Stack()))
		}

		// Log the full error server-side. Client gets the sanitized message.
		logFields = append(logFields, "error", err.Error())

		if status >= 500 {
			log.Error(c.Request().Context(), "request error", logFields...)
		} else {
			log.Warn(c.Request().Context(), "request error", logFields...)
		}

		// Set RFC 9457 Content-Type before writing body.
		c.Response().Header().Set(echo.HeaderContentType, "application/problem+json")
		_ = c.JSON(status, body)
	}
}

// validationErrors converts validator.ValidationErrors to RFC 9457 extension items.
func validationErrors(errs validator.ValidationErrors) []dto.ValidationError {
	items := make([]dto.ValidationError, 0, len(errs))
	for _, fe := range errs {
		field := fieldPath(fe)
		items = append(items, dto.ValidationError{
			Field:   field,
			Reason:  fe.Tag(),
			Message: tagMessage(field, fe.Tag(), fe.Param()),
		})
	}
	return items
}

// fieldPath names a failing field. Top-level fields keep their bare name; a
// field nested in a slice or struct keeps its path without the root type, for
// example "Images[2].AltText", so the client can tell which element failed.
func fieldPath(fe validator.FieldError) string {
	namespace := fe.Namespace()
	root := strings.IndexByte(namespace, '.')
	if root < 0 || !strings.ContainsAny(namespace[root+1:], ".[") {
		return fe.Field()
	}
	return namespace[root+1:]
}

// ponytail: simple lookup table for common validator tags instead of pulling in translator dependency.
func tagMessage(field, tag, param string) string {
	switch tag {
	case "required":
		return field + " is required"
	case "min":
		return field + " must be at least " + param + " characters"
	case "max":
		return field + " must be at most " + param + " characters"
	case "email":
		return field + " must be a valid email address"
	default:
		return field + " failed validation: " + tag
	}
}
