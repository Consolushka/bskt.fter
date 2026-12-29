package api_basketball

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStatisticsURL сверяет ссылку в отчёте с запросом клиента.
func TestStatisticsURL(t *testing.T) {
	var path string
	var headers http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.String()
		headers = r.Header.Clone()
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()
	client := NewClient(server.URL, "test-secret", 60000)
	_, err := client.PlayersStatistics(123, 0, 0)
	require.NoError(t, err)
	require.Equal(t, "/games/statistics/players?id=123", path)
	endpoint, ok := client.GameStatsEndpoint("123")
	require.True(t, ok)
	require.Equal(t, server.URL+path, endpoint.URL)
	require.Equal(t, "test-secret", headers.Get(endpoint.APIKeyHeader))
	_, err = client.PlayersStatistics(123, 8, 2)
	require.NoError(t, err)
	require.Equal(t, "/games/statistics/players?id=123&player=2&team=8", path)
}
