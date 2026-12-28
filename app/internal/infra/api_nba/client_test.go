package api_nba

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestClient_DynamicURLBuilding проверяет параметры и авторизацию запросов клиента.
func TestClient_DynamicURLBuilding(t *testing.T) {
	var capturedURL string
	var headers http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedURL = r.URL.String()
		headers = r.Header.Clone()
		assert.Equal(t, "test-secret", headers.Get("x-rapidapi-key"))
		assert.Equal(t, "v2.nba.api-sports.io", headers.Get("x-rapidapi-host"))
		assert.NotContains(t, capturedURL, "test-secret")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()

	client := NewClient(server.URL, "test-secret", 60000)

	t.Run("Games with multiple parameters", func(t *testing.T) {
		_, err := client.Games(1, "2023-01-01", "1", "2022", "10", "UTC")
		require.NoError(t, err)
		assert.Contains(t, capturedURL, "/games")
		assert.Contains(t, capturedURL, "id=1")
		assert.Contains(t, capturedURL, "date=2023-01-01")
		assert.Contains(t, capturedURL, "league=1")
		assert.Contains(t, capturedURL, "season=2022")
		assert.Contains(t, capturedURL, "team=10")
		assert.Contains(t, capturedURL, "timezone=UTC")
	})

	t.Run("PlayersStatistics with zero/empty values", func(t *testing.T) {
		_, err := client.PlayersStatistics(0, 123, 0, "")
		require.NoError(t, err)
		assert.Equal(t, "/players/statistics?game=123", capturedURL)
		endpoint, ok := client.GameStatsEndpoint("123")
		require.True(t, ok)
		assert.Equal(t, server.URL+capturedURL, endpoint.URL)
		assert.Equal(t, "test-secret", headers.Get(endpoint.APIKeyHeader))
		_, err = client.PlayersStatistics(2, 123, 8, "2024")
		require.NoError(t, err)
		assert.Equal(t, "/players/statistics?game=123&id=2&season=2024&team=8", capturedURL)
	})

	t.Run("PlayerInfo with multiple parameters and some zeros", func(t *testing.T) {
		_, err := client.PlayerInfo(101, "James", 0, 2023, "USA", "")
		require.NoError(t, err)
		assert.Contains(t, capturedURL, "/players")
		assert.Contains(t, capturedURL, "id=101")
		assert.Contains(t, capturedURL, "name=James")
		assert.NotContains(t, capturedURL, "team=")
		assert.Contains(t, capturedURL, "season=2023")
		assert.Contains(t, capturedURL, "country=USA")
		assert.NotContains(t, capturedURL, "search=")
	})
}
