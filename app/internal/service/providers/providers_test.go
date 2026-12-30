package providers

import (
	"IMP/app/internal/adapters/stats_provider"
	"IMP/app/internal/infra/api_basketball"
	"IMP/app/internal/infra/api_nba"
	"IMP/app/internal/infra/config"
	"IMP/app/internal/infra/espn"
	"IMP/app/internal/infra/infobasket"
	"IMP/app/internal/infra/sportoteka"
	"IMP/app/internal/ports"
	"IMP/app/pkg/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewProvider(t *testing.T) {
	extID := "12345"
	invalidExtID := "abc"
	sportotekaTag := "vbl"

	infobasketParams := map[string]interface{}{
		"leadHost": "tambov",
	}
	sportotekaParams := map[string]interface{}{
		"year": float64(2025),
	}
	emptyParams := map[string]interface{}{}

	cfg := config.ProvidersConfig{
		ApiSportApiKey:         "test-token",
		ApiNbaRateLimit:        10,
		ApiBasketballRateLimit: 10,
		InfobasketRateLimit:    25,
		SportotekaRateLimit:    25,
		EspnRateLimit:          60,
	}

	tests := []struct {
		name         string
		providerName string
		externalID   *string
		params       *map[string]interface{}
		wantErr      string
		expectedType string
	}{
		{
			name:         "returns API_NBA provider",
			providerName: ApiNba,
			wantErr:      "",
			expectedType: "api_nba",
		},
		{
			name:         "returns ESPN_NBA provider",
			providerName: EspnNba,
			expectedType: "espn_nba",
		},
		{
			name:         "returns error for unknown provider",
			providerName: "UNKNOWN",
			wantErr:      "unknown provider: UNKNOWN",
		},
		{
			name:         "returns error for INFOBASKET with nil external id",
			providerName: Infobasket,
			params:       &infobasketParams,
			wantErr:      "external id must be set",
		},
		{
			name:         "returns error for INFOBASKET with invalid external id",
			providerName: Infobasket,
			externalID:   &invalidExtID,
			params:       &infobasketParams,
			wantErr:      "invalid syntax",
		},
		{
			name:         "returns error for INFOBASKET with nil params",
			providerName: Infobasket,
			externalID:   &extID,
			params:       nil,
			wantErr:      "params must be set",
		},
		{
			name:         "returns error for INFOBASKET without leadHost",
			providerName: Infobasket,
			externalID:   &extID,
			params:       &emptyParams,
			wantErr:      "leadHost must be set",
		},
		{
			name:         "returns INFOBASKET provider",
			providerName: Infobasket,
			externalID:   &extID,
			params:       &infobasketParams,
			expectedType: "infobasket",
		},
		{
			name:         "returns error for SPORTOTEKA with nil external id",
			providerName: Sportoteka,
			params:       &sportotekaParams,
			wantErr:      "external id must be set",
		},
		{
			name:         "returns error for SPORTOTEKA with nil params",
			providerName: Sportoteka,
			externalID:   &sportotekaTag,
			params:       nil,
			wantErr:      "params must be set",
		},
		{
			name:         "returns error for SPORTOTEKA without year",
			providerName: Sportoteka,
			externalID:   &sportotekaTag,
			params:       &emptyParams,
			wantErr:      "year must be set",
		},
		{
			name:         "returns SPORTOTEKA provider",
			providerName: Sportoteka,
			externalID:   &sportotekaTag,
			params:       &sportotekaParams,
			expectedType: "sportoteka",
		},
		{
			name:         "returns API_BASKETBALL provider",
			providerName: ApiBasketball,
			externalID:   &extID,
			params:       &emptyParams,
			expectedType: "api_basketball",
		},
		{
			name:         "returns error for API_BASKETBALL with nil external id",
			providerName: ApiBasketball,
			params:       &emptyParams,
			wantErr:      "external id (league id) must be set",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			provider, err := NewProvider(tc.providerName, tc.externalID, tc.params, cfg, ports.PollOptions{})

			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error %q, got nil", tc.wantErr)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("expected error to contain %q, got %q", tc.wantErr, err.Error())
				}
				return
			}

			if err != nil {
				t.Fatalf("expected nil error, got %v", err)
			}
			if provider == nil {
				t.Fatal("expected non-nil provider")
			}

			switch tc.expectedType {
			case "api_nba":
				if _, ok := provider.(stats_provider.ApiNbaStatsProviderAdapter); !ok {
					t.Fatalf("expected ApiNbaStatsProviderAdapter, got %T", provider)
				}
			case "espn_nba":
				if _, ok := provider.(stats_provider.EspnNbaStatsProviderAdapter); !ok {
					t.Fatalf("expected EspnNbaStatsProviderAdapter, got %T", provider)
				}
			case "api_basketball":
				if _, ok := provider.(stats_provider.ApiBasketballStatsProviderAdapter); !ok {
					t.Fatalf("expected ApiBasketballStatsProviderAdapter, got %T", provider)
				}
			case "infobasket":
				if _, ok := provider.(stats_provider.InfobasketStatsProviderAdapter); !ok {
					t.Fatalf("expected InfobasketStatsProviderAdapter, got %T", provider)
				}
				scoped, ok := provider.(ports.TeamIdScopeProvider)
				if !ok {
					t.Fatalf("expected infobasket provider to report its team id scope")
				}
				if scoped.TeamIdScope() != "INFOBASKET:tambov" {
					t.Fatalf("unexpected team id scope: %s", scoped.TeamIdScope())
				}
			case "sportoteka":
				if _, ok := provider.(stats_provider.SportotekaStatsProviderAdapter); !ok {
					t.Fatalf("expected SportotekaStatsProviderAdapter, got %T", provider)
				}
			}
		})
	}
}

// TestInfobasketScope проверяет единое имя базы и отказ от недопустимых поддоменов.
func TestInfobasketScope(t *testing.T) {
	id := "12"
	for _, host := range []any{"reg", "Reg", "REG", "a.b", "-reg", "reg-", strings.Repeat("x", 64), 123} {
		params := map[string]any{"leadHost": host}
		source, err := NewProvider(Infobasket, &id, &params, config.ProvidersConfig{InfobasketRateLimit: 10}, ports.PollOptions{})
		if host == "Reg" || host == "reg" || host == "REG" {
			if err != nil || source.(ports.TeamIdScopeProvider).TeamIdScope() != "INFOBASKET:reg" {
				t.Fatalf("invalid scope for %v", host)
			}
		} else if err == nil {
			t.Fatalf("accepted invalid host %v", host)
		}
	}
}

// TestGameStatsSource сверяет описание запроса у клиента и у источника для отчёта.
func TestGameStatsSource(t *testing.T) {
	for _, tc := range []struct {
		scope, id, url, keyHeader string
		client                    GameStatsSource
	}{
		{EspnNba, "00123", "https://site.api.espn.com/apis/site/v2/sports/basketball/nba/summary?event=00123", "", espn.NewClient(60)},
		{ApiNba, "123", "https://v2.nba.api-sports.io/players/statistics?game=123", "x-rapidapi-key", api_nba.NewClient(api_nba.BaseURL, "test-secret", 60)},
		{ApiBasketball, "123", "https://v1.basketball.api-sports.io/games/statistics/players?id=123", "x-apisports-key", api_basketball.NewClient(api_basketball.BaseURL, "test-secret", 60)},
		{Sportoteka, "123", "https://basket.sportoteka.org/api/abc/games/game?id=123&lang=en", "", sportoteka.NewClient(60)},
		{"INFOBASKET:ReG", "123", "https://reg.infobasket.su/Widget/GetOnline/123?format=json&lang=ru", "", infobasket.NewInfobasketClient("reg", 60)},
		{"INFOBASKET:org", "123", "https://org.infobasket.su/Widget/GetOnline/123?format=json&lang=ru", "", infobasket.NewInfobasketClient("org", 60)},
	} {
		t.Run(tc.scope, func(t *testing.T) {
			source, err := NewGameStatsSource(tc.scope)
			require.NoError(t, err)
			invalidIDs := []string{"", "0", "00", "-1", "+1", " 1", "1?key=test", "1&two"}
			if tc.scope != EspnNba {
				invalidIDs = append(invalidIDs, "00123", strings.Repeat("9", 3500))
			}
			for _, target := range []GameStatsSource{source, tc.client} {
				endpoint, valid := target.GameStatsEndpoint(tc.id)
				require.True(t, valid)
				require.Equal(t, http.Endpoint{URL: tc.url, APIKeyHeader: tc.keyHeader}, endpoint)
				require.Equal(t, tc.keyHeader != "", endpoint.RequiresKey())
				for _, invalid := range invalidIDs {
					bad, accepted := target.GameStatsEndpoint(invalid)
					require.False(t, accepted)
					require.Empty(t, bad)
				}
			}
		})
	}
	for _, scope := range []string{"UNKNOWN", "INFOBASKET", "INFOBASKET:", "INFOBASKET:a.b", "INFOBASKET:x/y", "INFOBASKET:a@host"} {
		source, err := NewGameStatsSource(scope)
		require.Error(t, err)
		require.Nil(t, source)
	}
}
