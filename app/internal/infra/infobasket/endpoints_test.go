package infobasket

import (
	apphttp "IMP/app/pkg/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEndpoints сверяет поддомен и параметры календаря и протокола Infobasket.
func TestEndpoints(t *testing.T) {
	for _, host := range []string{"reg", "org"} {
		source, err := NewEndpoints(strings.ToUpper(host))
		require.NoError(t, err)
		require.Equal(t, "https://"+host+".infobasket.su", source.baseUrl)
	}
	for _, host := range []string{"", "reg.bad", "reg/test", "reg@host", "K"} {
		_, err := NewEndpoints(host)
		require.Error(t, err)
	}

	e, err := NewEndpoints("ReG")
	require.NoError(t, err)
	require.Equal(t, apphttp.Endpoint{URL: "https://reg.infobasket.su/Comp/GetCalendar/?comps=25&format=json"}, e.ScheduledGames(25))
	game, ok := e.GameStatsEndpoint("123")
	require.True(t, ok)
	require.Equal(t, apphttp.Endpoint{URL: "https://reg.infobasket.su/Widget/GetOnline/123?format=json&lang=ru"}, game)
}
