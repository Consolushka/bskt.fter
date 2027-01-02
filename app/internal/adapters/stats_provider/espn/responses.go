package espn

type ScoreboardResponse struct {
	Events []EventEntity `json:"events"`
}

type SummaryResponse struct {
	// Header содержит сведения для сверки протокола с календарём.
	Header struct {
		Id           string               `json:"id"`
		Competitions []SummaryCompetition `json:"competitions"`
	} `json:"header"`
	Boxscore BoxscoreEntity `json:"boxscore"`
}

// SummaryCompetition содержит стороны матча и доступное подтверждение результата.
type SummaryCompetition struct {
	// Date указывает время события, если оно передано.
	Date string `json:"date"`
	// Competitors содержит команды и итоговый счёт по сторонам.
	Competitors []CompetitorEntity `json:"competitors"`
	// Status различает отсутствие признака и явное отсутствие результата.
	Status struct {
		Type struct {
			Completed *bool `json:"completed"`
		} `json:"type"`
	} `json:"status"`
}

// AthleteResponse — карточка игрока из core API (sports.core.api.espn.com):
// только там дата рождения есть у всех игроков.
type AthleteResponse struct {
	Id          string `json:"id"`
	DisplayName string `json:"displayName"`
	DateOfBirth string `json:"dateOfBirth"` // "2002-09-30T07:00Z"; бывает пустым
}
