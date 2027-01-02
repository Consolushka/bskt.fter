package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Get выполняет GET-запрос и читает JSON-ответ в пределах 30 секунд.
func Get[T any](url string, headers *map[string]string) (T, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return GetWithContext[T](ctx, url, headers)
}

// GetWithContext выполняет GET-запрос и читает JSON-ответ, соблюдая срок и отмену вызывающего кода.
func GetWithContext[T any](ctx context.Context, rawURL string, headers *map[string]string) (T, error) {
	var result T

	if ctx == nil {
		return result, requestError(nil, "create request", "nil context", 0, nil)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return result, requestError(nil, "create request", "invalid URL", 0, nil)
	}

	if headers != nil {
		for key, value := range *headers {
			req.Header.Add(key, value)
		}
	}

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		status := 0
		if res != nil {
			status = res.StatusCode
		}
		return result, requestError(req.URL, "send request", "transport failure", status, err)
	}
	defer func() {
		_ = res.Body.Close()
	}()

	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusMultipleChoices {
		return result, requestError(req.URL, "check response", "unexpected status", res.StatusCode, nil)
	}
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return result, requestError(req.URL, "read response", "read failure", res.StatusCode, err)
	}

	if err := json.Unmarshal(body, &result); err != nil {
		return result, requestError(req.URL, "decode JSON", "invalid JSON response", res.StatusCode, err)
	}

	return result, nil
}

func requestError(target *url.URL, stage, category string, status int, cause error) error {
	message := http.MethodGet
	if target != nil && (target.Scheme == "http" || target.Scheme == "https") && target.Hostname() != "" {
		message += " " + strconv.Quote(target.Host+target.EscapedPath())
	}
	message += ": " + stage
	if status != 0 {
		message += fmt.Sprintf(" (HTTP status %d)", status)
	}
	// Ошибки транспорта и декодирования могут содержать данные запроса или ответа.
	switch {
	case errors.Is(cause, context.DeadlineExceeded):
		return fmt.Errorf("%s: %w", message, context.DeadlineExceeded)
	case errors.Is(cause, context.Canceled):
		return fmt.Errorf("%s: %w", message, context.Canceled)
	default:
		return errors.New(message + ": " + category)
	}
}
