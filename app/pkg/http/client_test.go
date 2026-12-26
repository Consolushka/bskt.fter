package http

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGetAddsDeadline проверяет срок запроса, передачу заголовков и чтение ответа.
func TestGetAddsDeadline(t *testing.T) {
	started := time.Now()
	body := &testResponseBody{Reader: strings.NewReader(`{"points":12}`)}
	headers := map[string]string{"x-rapidapi-key": "test-rapid-key", "x-apisports-key": "test-sports-key"}
	useTransport(t, func(req *http.Request) (*http.Response, error) {
		deadline, ok := req.Context().Deadline()
		assert.True(t, ok, "request deadline is missing")
		assert.False(t, deadline.Before(started.Add(30*time.Second)))
		assert.False(t, deadline.After(time.Now().Add(30*time.Second)))
		assert.Equal(t, http.MethodGet, req.Method)
		for key, value := range headers {
			assert.Equal(t, value, req.Header.Get(key))
		}
		return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
	})

	got, err := Get[map[string]int]("https://provider.test/games", &headers)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"points": 12}, got)
	assert.True(t, body.closed)
}

// TestGetWithContextKeepsDeadline проверяет, что запрос сохраняет срок вызывающего кода.
func TestGetWithContextKeepsDeadline(t *testing.T) {
	deadline := time.Now().Add(time.Minute)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	useTransport(t, func(req *http.Request) (*http.Response, error) {
		got, ok := req.Context().Deadline()
		assert.True(t, ok)
		assert.Equal(t, deadline, got)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})

	_, err := GetWithContext[map[string]int](ctx, "https://provider.test/games", nil)
	require.NoError(t, err)
}

// TestGetWithContextStopsOnCancellation проверяет причину отмены запроса.
func TestGetWithContextStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	useTransport(t, func(req *http.Request) (*http.Response, error) {
		cancel()
		return nil, fmt.Errorf("transport detail: %w", req.Context().Err())
	})

	_, err := GetWithContext[map[string]int](ctx, "https://provider.test/games", nil)
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorContains(t, err, "send request")
	assert.NotContains(t, err.Error(), "transport detail")
}

// TestGetWithContextStopsReadingAtDeadline проверяет срок чтения зависшего ответа и закрытие тела.
func TestGetWithContextStopsReadingAtDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	body := &testResponseBody{}
	useTransport(t, func(req *http.Request) (*http.Response, error) {
		body.Reader = readerFunc(func([]byte) (int, error) {
			select {
			case <-req.Context().Done():
				return 0, fmt.Errorf("body detail: %w", req.Context().Err())
			case <-time.After(time.Second):
				return 0, errors.New("test request did not time out")
			}
		})
		return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
	})

	_, err := GetWithContext[map[string]int](ctx, "https://provider.test/games", nil)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.ErrorContains(t, err, "read response")
	require.ErrorContains(t, err, "HTTP status 200")
	assert.NotContains(t, err.Error(), "body detail")
	assert.True(t, body.closed)
}

// TestGetWithContextHidesRequestAndResponseData проверяет безопасную диагностику каждого этапа запроса.
func TestGetWithContextHidesRequestAndResponseData(t *testing.T) {
	const endpoint = "https://private-user:private-password@provider.test:8443/games%2Fseason?q=private-query#private-fragment"
	const privateBody = "private-body"
	headers := map[string]string{"x-rapidapi-key": "private-rapid-key", "x-apisports-key": "private-sports-key"}
	privateValues := []string{"private-user", "private-password", "private-query", "private-fragment", privateBody, "private-malformed", "private-json-detail"}
	for _, value := range headers {
		privateValues = append(privateValues, value)
	}
	nested := errors.New(strings.Join(privateValues, " "))

	for _, tc := range []struct {
		name       string
		endpoint   string
		ctx        context.Context
		status     int
		body       io.Reader
		transport  error
		wantTarget bool
		wantError  string
	}{
		{name: "nil context", endpoint: endpoint, wantError: "create request: nil context"},
		{name: "invalid URL", endpoint: "https://private-malformed%zz/path?q=private-query", ctx: context.Background(), wantError: "create request: invalid URL"},
		{name: "opaque URL", endpoint: "https:private-malformed?q=private-query", ctx: context.Background(), transport: nested, wantError: "send request: transport failure"},
		{name: "transport", endpoint: endpoint, ctx: context.Background(), transport: nested, wantTarget: true, wantError: "send request: transport failure"},
		{name: "read", endpoint: endpoint, ctx: context.Background(), body: readerFunc(func([]byte) (int, error) { return 0, nested }), status: http.StatusOK, wantTarget: true, wantError: "read response (HTTP status 200): read failure"},
		{name: "status", endpoint: endpoint, ctx: context.Background(), status: http.StatusInternalServerError, body: readerFunc(func(buf []byte) (int, error) {
			return copy(buf, privateBody), io.ErrUnexpectedEOF
		}), wantTarget: true, wantError: "check response (HTTP status 500): unexpected status"},
		{name: "JSON syntax", endpoint: endpoint, ctx: context.Background(), status: http.StatusOK, body: strings.NewReader(privateBody), wantTarget: true, wantError: "decode JSON (HTTP status 200): invalid JSON response"},
		{name: "custom JSON", endpoint: endpoint, ctx: context.Background(), status: http.StatusOK, body: strings.NewReader(`"private-json-detail"`), wantTarget: true, wantError: "decode JSON (HTTP status 200): invalid JSON response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &testResponseBody{Reader: tc.body}
			useTransport(t, func(*http.Request) (*http.Response, error) {
				if tc.transport != nil {
					return nil, tc.transport
				}
				require.NotNil(t, tc.body, "request must fail before reaching the transport")
				return &http.Response{StatusCode: tc.status, Body: body, Status: privateBody}, nil
			})

			_, err := GetWithContext[rejectingJSON](tc.ctx, tc.endpoint, &headers)
			require.Error(t, err)
			assert.Regexp(t, `^GET[ :]`, err.Error())
			assert.Equal(t, tc.wantTarget, strings.Contains(err.Error(), "provider.test:8443/games%2Fseason"))
			for _, value := range privateValues {
				assert.NotContains(t, err.Error(), value)
			}
			require.NotErrorIs(t, err, nested)
			require.ErrorContains(t, err, tc.wantError)
			assert.Equal(t, tc.body != nil, body.closed)
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

// RoundTrip передаёт запрос функции, подставленной в тесте.
func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type readerFunc func([]byte) (int, error)

// Read читает данные с помощью функции, подставленной в тесте.
func (f readerFunc) Read(p []byte) (int, error) {
	return f(p)
}

type testResponseBody struct {
	io.Reader
	closed bool
}

// Close отмечает, что клиент закрыл тело ответа.
func (b *testResponseBody) Close() error {
	b.closed = true
	return nil
}

type rejectingJSON struct{}

// UnmarshalJSON возвращает ошибку, содержащую исходное значение из ответа.
func (*rejectingJSON) UnmarshalJSON(data []byte) error {
	return fmt.Errorf("could not decode %s", data)
}

func useTransport(t *testing.T, f roundTripFunc) {
	t.Helper()
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	http.DefaultTransport = f
}
