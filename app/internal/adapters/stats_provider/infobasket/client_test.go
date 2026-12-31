package infobasket

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStatisticsURL сверяет ссылку в отчёте с запросом клиента.
func TestStatisticsURL(t *testing.T) {
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.String()
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()
	for _, host := range []string{"reg", "org"} {
		client := NewInfobasketClient(host, NewLimiter(60))
		client.baseUrl = server.URL
		_, err := client.BoxScore("123")
		require.NoError(t, err)
		require.Equal(t, "/Widget/GetOnline/123?format=json&lang=ru", path)
		endpoint, ok := client.GameStatsEndpoint("123")
		require.True(t, ok)
		require.Equal(t, server.URL+path, endpoint.URL)
		require.False(t, endpoint.RequiresKey())
		_, err = client.BoxScore("1?key=test")
		require.Error(t, err)
	}
}
