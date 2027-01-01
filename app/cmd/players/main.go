package main

import (
	"IMP/app/database"
	"IMP/app/internal/adapters/players_repo"
	"IMP/app/internal/adapters/stats_provider"
	"IMP/app/internal/core/players"
	"IMP/app/internal/infra/config"
	"IMP/app/internal/ports"
	"IMP/app/internal/service"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ilyakaznacheev/cleanenv"
)

type repository interface {
	ports.PlayerReviewRepo
	ports.PlayerReportRepo
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "report" {
		// Закрытый канал вывода должен дать ошибку записи и код 1.
		signal.Ignore(syscall.SIGPIPE)
	}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, stats_provider.NewSources(), openRepo))
}

func openRepo() (repository, error) {
	var cfg config.DatabaseConfig
	if err := cleanenv.ReadEnv(&cfg); err != nil {
		return nil, fmt.Errorf("read database settings: %w", err)
	}
	db, err := database.Open(cfg)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	return players_repo.NewGormRepo(db), nil
}

func run(args []string, out, stderr io.Writer, sources ports.StatsSources, open func() (repository, error)) int {
	cmd := parse(sources, args, out)
	if cmd == nil {
		_, _ = fmt.Fprintln(stderr, `Неверные аргументы. Используйте
players report --stdout
players distinct [--undo] ID ID
players link --scope SOURCE --external-id ID --player ID
players merge --keep ID --from ID [--apply [--confirm-source-date SOURCE/ID=YYYY-MM-DD ...]]`)
		return 2
	}
	repo, err := open()
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "Не удалось подключиться к базе данных")
		return 1
	}
	output, err := cmd(repo)
	if err != nil {
		var reason players.ReviewError
		if errors.As(err, &reason) {
			_, _ = fmt.Fprintln(stderr, reason)
		} else {
			_, _ = fmt.Fprintln(stderr, "Ошибка выполнения операции с игроками")
		}
		return 1
	}
	if output == "" {
		return 0
	}
	if _, err := io.WriteString(out, output); err != nil {
		_, _ = fmt.Fprintln(stderr, "Не удалось вывести результат операции")
		return 1
	}
	return 0
}

type command func(repository) (string, error)

func parse(sources ports.StatsSources, args []string, out io.Writer) command {
	if len(args) == 0 {
		return nil
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	switch args[0] {
	case "report":
		return parseReport(sources, fs, args[1:], out)
	case "distinct":
		return parseDistinct(fs, args[1:])
	case "link":
		return parseLink(sources, fs, args[1:])
	case "merge":
		return parseMerge(sources, fs, args[1:])
	}
	return nil
}

func parseReport(sources ports.StatsSources, fs *flag.FlagSet, args []string, out io.Writer) command {
	stdout := fs.Bool("stdout", false, "")
	if fs.Parse(args) != nil || fs.NArg() != 0 || !*stdout {
		return nil
	}
	return func(repo repository) (string, error) {
		err := service.NewPlayerReport(repo).Full(context.Background(), func(pair players.Duplicate) error {
			return service.WritePlayerPair(sources, out, pair)
		})
		if err != nil {
			return "", fmt.Errorf("player report: %w", err)
		}
		return "", nil
	}
}

func parseDistinct(fs *flag.FlagSet, args []string) command {
	undo := fs.Bool("undo", false, "")
	if fs.Parse(args) != nil || fs.NArg() != 2 {
		return nil
	}
	pair, err := players.NewDistinctPair(playerID(fs.Arg(0)), playerID(fs.Arg(1)))
	if err != nil {
		return nil
	}
	return func(repo repository) (string, error) {
		return "", repo.SetDistinct(pair.PlayerId1, pair.PlayerId2, !*undo)
	}
}

func parseLink(sources ports.StatsSources, fs *flag.FlagSet, args []string) command {
	source := singleValue(fs, "scope")
	id := singleValue(fs, "external-id")
	player := singleValue(fs, "player")
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		return nil
	}
	scope, err := linkScope(sources, *source, *id)
	local := playerID(*player)
	if err != nil || local == 0 {
		return nil
	}
	return func(repo repository) (string, error) {
		return "", repo.LinkExternalId(scope, *id, local)
	}
}

// linkScope проверяет обязательный внешний номер и возвращает источник в том же виде, что при импорте.
func linkScope(sources ports.StatsSources, scope, id string) (string, error) {
	source, err := sources.ByScope(scope)
	if err != nil {
		return "", fmt.Errorf("invalid source: %w", err)
	}
	present, err := source.CheckID(id)
	if err != nil {
		return "", fmt.Errorf("invalid player ID: %w", err)
	}
	if !present {
		return "", errors.New("player ID is required")
	}
	return source.Scope(), nil
}

// Повтор флага не должен молча менять выбранного игрока или источник.
func singleValue(fs *flag.FlagSet, name string) *string {
	var value string
	fs.Func(name, "", func(raw string) error {
		if value != "" || raw == "" {
			return errors.New("пустое или повторное значение")
		}
		value = raw
		return nil
	})
	return &value
}

func playerID(raw string) uint {
	// players.id — PostgreSQL serial, допускающий до 2³¹−1.
	id, err := strconv.ParseUint(raw, 10, 31)
	if err != nil {
		return 0
	}
	return uint(id)
}

func parseMerge(sources ports.StatsSources, fs *flag.FlagSet, args []string) command {
	keep := singleValue(fs, "keep")
	from := singleValue(fs, "from")
	apply := fs.Bool("apply", false, "")
	var dates []players.SourceDateConfirmation
	seen := make(map[string]bool)
	fs.Func("confirm-source-date", "", func(value string) error {
		confirmation, err := parseSourceDate(sources, value)
		if err != nil {
			return err
		}
		key := confirmation.Scope + "/" + confirmation.ExternalId
		if seen[key] {
			return errors.New("duplicate source date confirmation")
		}
		seen[key] = true
		dates = append(dates, confirmation)
		return nil
	})
	if fs.Parse(args) != nil || fs.NArg() != 0 || (!*apply && len(dates) > 0) {
		return nil
	}
	target, source := playerID(*keep), playerID(*from)
	if _, err := players.NewDistinctPair(target, source); err != nil {
		return nil
	}
	return func(repo repository) (string, error) {
		if !*apply {
			plan, err := repo.PreviewMerge(target, source)
			if err != nil {
				return "", fmt.Errorf("preview: %w", err)
			}
			return formatPlan(plan), nil
		}
		result, err := repo.Merge(target, source, dates)
		if err != nil {
			return "", fmt.Errorf("merge: %w", err)
		}
		return fmt.Sprintf("Сохранён игрок %d. Перенесено строк статистики %d, привязок %d, отметок %d.\n",
			result.KeepId, result.Stats, result.Links, result.Marks), nil
	}
}

func parseSourceDate(sources ports.StatsSources, value string) (players.SourceDateConfirmation, error) {
	source, rest, _ := strings.Cut(value, "/")
	id, rawDate, _ := strings.Cut(rest, "=")
	scope, err := linkScope(sources, source, id)
	if err != nil {
		return players.SourceDateConfirmation{}, fmt.Errorf("invalid confirmation: %w", err)
	}
	day, err := time.Parse(time.DateOnly, rawDate)
	if err != nil || day.Year() == 0 || !players.IsKnownBirthDate(day) {
		return players.SourceDateConfirmation{}, errors.New("invalid source birth date")
	}
	return players.SourceDateConfirmation{Scope: scope, ExternalId: id, Date: day}, nil
}

func formatPlan(p players.MergePlan) string {
	var out strings.Builder
	fmt.Fprintf(&out, "Оставить %d %q, дата рождения %s\nУдалить %d %q, дата рождения %s\nПеренести строк статистики %d\n",
		p.Keep.Id, p.Keep.FullName, date(&p.Keep.BirthDate), p.From.Id, p.From.FullName, date(&p.From.BirthDate), p.Stats)
	if p.Distinct {
		fmt.Fprintln(&out, "Слияние запрещено, сначала отмените отметку «разные люди»")
	}
	if p.DateLoss {
		fmt.Fprintln(&out, "Слияние приведёт к потере даты рождения. Поменяйте направление или уточните дату у --keep")
	}
	for _, c := range p.Conflicts {
		fmt.Fprintf(&out, "Конфликт статистики в игре %d за команду %d\n", c.GameId, c.TeamId)
	}
	for _, l := range p.KeepLinks {
		fmt.Fprintf(&out, "Оставить %s/%s, исключение %s\n", l.Scope, l.ExternalId, date(l.ConfirmedSourceBirthDate))
	}
	for _, l := range p.Links {
		key := l.Scope + "/" + l.ExternalId
		fmt.Fprintf(&out, "Перенести %s, исключение %s → ", key, date(l.ConfirmedSourceBirthDate))
		switch {
		case p.DateLoss:
			fmt.Fprintln(&out, "перенос запрещён")
		case l.Conflict:
			fmt.Fprintln(&out, "перенос запрещён, три разные даты")
		case l.NextDate != nil:
			fmt.Fprintf(&out, "%s, требуется --confirm-source-date %s=%s\n", date(l.NextDate), key, date(l.NextDate))
		default:
			fmt.Fprintln(&out, "нет, подтверждение не требуется")
		}
	}
	for _, m := range p.Marks {
		fmt.Fprintf(&out, "Разные люди (%d, %d) → (%d, %d)", m.Before.PlayerId1, m.Before.PlayerId2, m.After.PlayerId1, m.After.PlayerId2)
		if m.Exists {
			out.WriteString(" (уже отмечены)")
		}
		out.WriteByte('\n')
	}
	return out.String()
}

func date(day *time.Time) string {
	if day == nil {
		return "нет"
	}
	if !players.IsKnownBirthDate(*day) {
		return "неизвестна"
	}
	return day.Format(time.DateOnly)
}
