# Исправление привязок игроков в PostgreSQL

Если игрок уже есть в базе и внешний номер свободен, используй [команду привязки](player-review.md#привязка-номера). Для остальных случаев выбери процедуру.

- [Зарегистрировать тёзку с подтверждённой датой рождения](#зарегистрировать-тёзку-с-подтверждённой-датой-рождения)
- [Разрешить или отменить дополнительную дату для одного внешнего ID](#разрешить-или-отменить-дополнительную-дату-для-одного-внешнего-id)
- [Перенести ошибочную привязку и выбранную статистику без слияния](#перенести-ошибочную-привязку-и-выбранную-статистику-без-слияния)

Сначала сверь исходные протоколы и сделай резервную копию. Замени условные данные в `DECLARE` или `EXECUTE`. Каждый пример по умолчанию завершается `ROLLBACK`. После сверки результата повтори весь блок с `COMMIT` вместо `ROLLBACK`. При ошибке откати транзакцию и проверь данные заново. После фиксации сверь владельца номера и [повтори опрос за нужный день в UTC](game-import.md#повтор-импорта).

## Зарегистрировать тёзку с подтверждённой датой рождения

Если оба тёзки впервые пришли в одном матче без дат, матч мог откатиться целиком. Для разных людей нужна хотя бы одна реальная дата. Пока неизвестны обе, оставь матч отложенным. Если ID игрока в базе уже известен и внешний номер свободен, достаточно команды [`players link`](player-review.md#привязка-номера).

Для нового игрока задай точное имя, подтверждённую дату, источник и номер. У Infobasket используй проверенный поддомен в нижнем регистре. У ESPN номер остаётся строкой. Для остальных источников требуется положительное число без знака и ведущих нулей. Проверь совпадение имени и дня рождения с нужным человеком до записи.

```sql
BEGIN;
DO $$
DECLARE
    person text := 'Иван Петров';
    born date := '2000-01-02';
    src text := 'INFOBASKET:reg';
    ext text := '123';
    pid int;
    owner_id int;
BEGIN
    IF person IS NULL OR btrim(person) = '' OR born IS NULL OR born = DATE '0001-01-01'
       OR NOT COALESCE(CASE
          WHEN src = 'ESPN_NBA' THEN ext COLLATE "C" ~ '^[0-9]+$' AND ext COLLATE "C" ~ '[1-9]'
          WHEN src IN ('API_NBA', 'API_BASKETBALL', 'SPORTOTEKA')
            OR src COLLATE "C" ~ '^INFOBASKET:[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'
          THEN ext COLLATE "C" ~ '^[1-9][0-9]*$' AND ext::bigint > 0
          ELSE false END, false) THEN
        RAISE EXCEPTION 'Invalid player data or source ID';
    END IF;

    pid := (SELECT id FROM players
            WHERE full_name = btrim(person) AND birth_date_at::date = born FOR UPDATE);
    SELECT player_id INTO owner_id FROM player_external_ids
    WHERE scope = src AND external_id = ext FOR UPDATE;
    IF owner_id IS NOT NULL AND owner_id IS DISTINCT FROM pid THEN
        RAISE EXCEPTION 'ID already belongs to player %', owner_id;
    END IF;
    IF pid IS NULL THEN
        INSERT INTO players(full_name, birth_date_at) VALUES (btrim(person), born)
        RETURNING id INTO pid;
    END IF;
    IF owner_id IS NULL THEN
        INSERT INTO player_external_ids(scope, external_id, player_id) VALUES (src, ext, pid);
    END IF;
    RAISE NOTICE 'Player ID %', pid;
END $$;
ROLLBACK;
```

Запрос вернёт ID в сообщении `NOTICE`. При создании игрока пробный запуск расходует значение последовательности даже при откате. Бери ID из окончательного запуска. Несколько совпадений по календарному дню, чужой номер или проигранная конкурентная вставка отменяют операцию. Повтор для того же владельца сохраняет существующую привязку.

## Разрешить или отменить дополнительную дату для одного внешнего ID

Передай ID игрока, ожидаемую основную дату, источник, номер, старое и новое значения исключения. Для снятия укажи действующее исключение пятым параметром и `NULL` шестым. Для фиксации запрос должен вернуть ровно одну строку с ожидаемым ID. При нуле строк проверь владельца, обе даты и источник.

```sql
BEGIN;
PREPARE set_extra_date(int, date, text, text, date, date) AS
WITH owner AS (
    SELECT id FROM players
    WHERE id = $1 AND birth_date_at::date = $2
      AND $2 <> DATE '0001-01-01'
    FOR UPDATE
)
UPDATE player_external_ids AS link
SET confirmed_source_birth_date = $6
FROM owner
WHERE link.player_id = owner.id
  AND link.scope = $3 AND link.external_id = $4
  AND link.confirmed_source_birth_date IS NOT DISTINCT FROM $5
  AND ($6 IS NULL OR $6 NOT IN ($2, DATE '0001-01-01'))
RETURNING link.player_id;
EXECUTE set_extra_date(42, DATE '2000-01-02', 'INFOBASKET:reg', '123', NULL, DATE '2000-01-01');
DEALLOCATE set_extra_date;
ROLLBACK;
```

## Перенести ошибочную привязку и выбранную статистику без слияния

По исходным протоколам найди конкретные `game_team_player_stats.id`. Источник матча сам по себе не доказывает, кто сыграл. Укажи только проверенные строки, ожидаемого владельца, прежнее исключение и дату рождения нового владельца. Если переносить нечего, укажи `ARRAY[]::int[]`. На время исправления останови импорт затронутых турниров и повторно проверь список строк.

```sql
BEGIN;
DO $$
DECLARE
    old_id int := 42;
    new_id int := 43;
    src text := 'INFOBASKET:reg';
    ext text := '123';
    new_birth date := '1998-06-07';
    old_extra date := NULL;
    rows_to_move int[] := ARRAY[9001, 9002];
    n int;
BEGIN
    PERFORM id FROM players WHERE id IN (old_id, new_id) ORDER BY id FOR UPDATE;
    GET DIAGNOSTICS n = ROW_COUNT;
    IF n <> 2 THEN RAISE EXCEPTION 'Expected two players'; END IF;

    UPDATE player_external_ids
    SET player_id = new_id, confirmed_source_birth_date = NULL
    WHERE scope = src AND external_id = ext AND player_id = old_id
      AND confirmed_source_birth_date IS NOT DISTINCT FROM old_extra
      AND EXISTS (SELECT 1 FROM players WHERE id = new_id AND birth_date_at::date = new_birth);
    IF NOT FOUND THEN RAISE EXCEPTION 'Link changed'; END IF;

    UPDATE game_team_player_stats SET player_id = new_id
    WHERE id = ANY(rows_to_move) AND player_id = old_id;
    GET DIAGNOSTICS n = ROW_COUNT;
    IF n IS DISTINCT FROM cardinality(rows_to_move) THEN
        RAISE EXCEPTION 'Unexpected number of statistics rows';
    END IF;
END $$;
ROLLBACK;
```

Оба игрока остаются в БД. Ограничение уникальности по матчу, команде и игроку отменяет перенос при пересечении статистики. Старое исключение сбрасывается. Если для нового владельца подтверждена дополнительная дата, задай её по предыдущей инструкции до возобновления импорта.
