package cached_remote_resource

import (
	"IMP/app/internal/infra/infobasket"
	"IMP/app/internal/ports"
	"errors"
	"strconv"
	"time"
)

// InfoBasketCachedResource хранит расписание одного соревнования в пределах базы Infobasket.
type InfoBasketCachedResource struct {
	leadHost             string
	getScheduleGamesFunc func(compId int) ([]infobasket.GameScheduleDto, error)
	compId               int
}

// Load запрашивает и проверяет расписание до сохранения файла.
func (i InfoBasketCachedResource) Load() (any, error) {
	data, err := i.getScheduleGamesFunc(i.compId)
	if err != nil {
		return nil, err
	}

	if data == nil {
		return nil, errors.New("missing Infobasket schedule")
	}
	return data, nil
}

// LocalFileName разделяет расписания с одинаковым номером соревнования на разных поддоменах.
func (i InfoBasketCachedResource) LocalFileName() string {
	return "infobasket_schedule_games_" + i.leadHost + "_" + strconv.Itoa(i.compId) + ".json"
}

// GetLifeTime ограничивает срок хранения одними сутками.
func (i InfoBasketCachedResource) GetLifeTime() time.Duration {
	return 24 * time.Hour
}

// NewInfobasketCachedResource принимает проверенный поддомен в нижнем регистре.
func NewInfobasketCachedResource(getScheduleGamesFunc func(compId int) ([]infobasket.GameScheduleDto, error), compId int, leadHost string) ports.CachedRemoteResource {
	return &InfoBasketCachedResource{
		getScheduleGamesFunc: getScheduleGamesFunc,
		compId:               compId, leadHost: leadHost,
	}
}

var _ ports.CachedRemoteResource = (*InfoBasketCachedResource)(nil)
