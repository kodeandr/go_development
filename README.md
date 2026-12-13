# Cashcraft — система аналитики личных трат

Автор — Денис Коробов.

[Запуск проекта на Go](#локальный-запуск) · [Проверка Redis](#проверка-redis) · [Критерии обеих дисциплин](docs/requirements.md)

Cashcraft учитывает расходы в рублях, проверяет месячные бюджеты и строит отчёт
за выбранные даты. Google Таблицы служат интерфейсом для отправки расходов,
установки лимитов и просмотра отчёта.

## Демонстрация

[Google Таблица Cashcraft](https://docs.google.com/spreadsheets/d/1cN2SCB9JDhwxfHJQyWhCvcOAcdc7K0lezbycf2IN5Zk/edit?usp=sharing) · [Видео с вводом расходов и обновлением отчёта (1 мин 2 с)](https://drive.google.com/file/d/1LW79HZCAHitNfPyP4BNE_mYAupgbAj8P/view?usp=sharing)

Для проверки в своей копии таблицы [настройте подключение к API и триггер отправки](sheets/README.md).

| Компонент | Назначение |
| --- | --- |
| Gateway | HTTP, проверка JWT, преобразование запросов и ошибок gRPC |
| Auth | Регистрация, хеширование паролей Argon2id, выпуск JWT Ed25519 |
| Ledger | Бюджеты, расходы, отчёты, повтор запросов и CSV |
| PostgreSQL и Redis | Раздельные SQL-схемы и роли для Auth и Ledger, кеш отчётов и списков бюджетов в Redis |

[OpenAPI](api/openapi.yaml) · [gRPC-контракты](api/rpc/cashcraft.proto) · [Google Таблицы](sheets/README.md) · [Чек-лист](docs/requirements.md)

## Локальный запуск

Понадобятся Docker с Compose v2 и Go 1.24+ для генератора ключей и локальных
тестов. Выполняйте команды из корня репозитория.

```bash
cp .env.example .env
go run ./auth/cmd/keygen
```

Заполните в `.env` три разных пароля PostgreSQL и две строки ключей из вывода
генератора. В PowerShell используйте `Copy-Item .env.example .env`.
`JWT_PRIVATE_KEY` используется только сервисом Auth. Gateway и Ledger
проверяют подпись по `JWT_PUBLIC_KEY`. По умолчанию токен действует 30 минут.

```bash
docker compose up -d --build --wait
docker compose ps -a
curl -fsS http://localhost:8080/ping
```

Goose запускается в одноразовом контейнере `migrate` после healthcheck базы.
Код выхода `0` означает, что Auth и Ledger могут стартовать. `/ping` отвечает
`pong`. PostgreSQL, Redis и gRPC-сервисы доступны внутри сети Compose. Локальный
HTTP-порт настраивается через `GATEWAY_PORT`.

```bash
docker compose logs migrate ledger gateway
```

После проверок остановите стенд командой `docker compose down`. Она сохраняет том `final_postgres_data`. Финальный проект использует новую
схему с владельцами расходов. Данные из учебного тома ДЗ №11 можно перенести
через CSV по своему аккаунту.

Если Docker использует HTTPS-прокси с собственным CA, передайте сборщику PEM
с доверенной цепочкой как секрет BuildKit `build_ca` для сборок `auth`,
`ledger`, `gateway` и `migrate`. Секрет читается во время загрузки Go-модулей.

## Публичный HTTPS для Google Таблиц

### Tuna

Поднимите Compose по инструкции локального запуска и проверьте
`http://127.0.0.1:8080/ping`. Если в `.env` изменён `GATEWAY_PORT`,
подставьте его в URL и команду Tuna. Используйте `GATEWAY_BIND=127.0.0.1`.
Установите [Tuna CLI](https://tuna.am/docs/tunnels/) и возьмите выданный
аккаунту постоянный поддомен из кабинета. Выполните команды в отдельном терминале.

```text
tuna login
tuna http 127.0.0.1:8080 --subdomain=ВАШ_ПОДДОМЕН
```

Возьмите HTTPS-адрес из вывода Tuna. По пути `/ping` должен прийти
`200` с телом `pong`, а запрос к `/api/budgets` без токена должен
вернуть `401`. В PowerShell для проверки используйте `curl.exe -i`.
Укажите HTTPS-адрес в меню **Cashcraft → Указать адрес API** в личной
копии таблицы. Все операции с бюджетами, расходами и отчётом идут на
один Gateway. [Документация HTTP-туннелей Tuna](https://tuna.am/docs/tunnels/http/)

Постоянный поддомен сохраняет адрес при перезапуске. Для проверки
преподавателем нужны работающие Compose и Tuna на включённом компьютере.
Для проверки в произвольное время запустите их на постоянно доступном хосте.

### Caddy на сервере

Для запуска и проверки Gateway на виртуальной машине см. [развёртывание на ВМ](gateway/README_DEPLOY.md).

На сервере с Docker направьте DNS своего домена на сервер, откройте входящие
TCP-порты 80 и 443 и задайте `PUBLIC_HOST=finance.example.com` в `.env`.
Поднимите профиль `public`.

```bash
docker compose --profile public up -d --build --wait
curl -fsS https://finance.example.com/ping
```

Caddy выдаёт TLS-сертификат и передаёт запросы Gateway. Скопируйте этот
HTTPS-адрес в личную копию таблицы и установите триггер с помощью
[инструкции](sheets/README.md).

## Защищённый запрос

Открыты `GET /ping`, регистрация и вход. Остальные маршруты требуют JWT.
Суммы передаются десятичными строками с точкой. Дата — `YYYY-MM-DD`, месяц
бюджета — `YYYY-MM`.

```bash
API=http://localhost:8080
# Подставьте свои тестовые учётные данные. jq извлекает JWT из ответа.
CREDS='{"email":"demo@example.test","password":"change-this-demo-pass"}'
curl -fsS "$API/api/auth/register" -H 'Content-Type: application/json' -d "$CREDS"
TOKEN=$(curl -fsS "$API/api/auth/login" -H 'Content-Type: application/json' -d "$CREDS" | jq -r .access_token)

curl -fsS "$API/api/budgets" -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"category":"Транспорт","month":"2026-12","limit":"3000.00"}'

curl -fsS "$API/api/transactions" -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -H 'Idempotency-Key: december-pass' \
  -d '{"category":"Транспорт","date":"2026-12-01","amount":"2240.00","description":"Проездной"}'

curl -fsS "$API/api/budgets?month=2026-12" -H "Authorization: Bearer $TOKEN"
curl -fsS "$API/api/transactions" -H "Authorization: Bearer $TOKEN"
curl -fsS "$API/api/reports/summary?from=2026-12-01&to=2026-12-31" -H "Authorization: Bearer $TOKEN"

curl -fsS "$API/api/transactions/import.csv" -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: text/csv' -H 'Idempotency-Key: december-bank-file' \
  --data-binary @examples/december.csv
curl -fsS "$API/api/transactions/export.csv?from=2026-12-01&to=2026-12-31" \
  -H "Authorization: Bearer $TOKEN" -o transactions.csv
```

Пустые списки возвращаются как `[]`. Ошибки содержат `error.code`,
`error.message` и `request_id`. Превышение бюджета даёт `409 BUDGET_EXCEEDED`
с запрошенной суммой и остатком. `503` означает, что gRPC-сервис недоступен.
При истечении общего лимита Gateway возвращает `504 TIMEOUT`.
Параметр `GATEWAY_REQUEST_TIMEOUT` по умолчанию равен `5s`.

## Что проверить на защите

- **Одна покупка из двух.** В декабре у «Транспорта» бюджет 3 000 ₽ и расход
  2 240 ₽. Два одновременных запроса по 500 ₽ дают один `201` и один `409`.
  Блокировка строки владельца действует в PostgreSQL, в том числе для разных
  экземпляров Ledger и для изменения бюджета. Отчёт показывает 2 740 ₽ и 91,33 %.
- **Безопасный повтор.** Повтор успешного запроса с прежним ключом даёт `200`
  и прежний ID. Импорт [december.csv](examples/december.csv) на этом шаге
  проводит 260 ₽ и возвращает два отказа. Повтор того же файла с тем же
  ключом учитывает проведённую строку в `replayed`. Изменённый файл
  с прежним ключом даёт `409`. При таймауте уже проведённые строки
  сохраняются, поэтому для повтора используйте прежний ключ и файл.
- **Отчёт и выгрузка.** В отчёт входят расходы по обеим границам периода.
  Знаменатель процента — сумма полных месячных лимитов. Если в одном
  из месяцев категория имеет расходы без бюджета, доля и остаток равны
  `null`. После импорта итог и сумма в CSV составляют 3 000 ₽.
  Повторный отчёт даёт `cache=hit` в логах Ledger. Запись расхода или
  изменение бюджета повышает версию владельца и приводит к `cache=miss`.
  TTL отчёта — пять минут.

[Короткая запись локального прогона](examples/demo.mp4) показывает работу Apps Script
на модели ячеек и запросы к реальному API. Для прогона модели отдельно используйте
`API_URL=http://localhost:8080 node scripts/check-sheets.js`.

Автоматически пройти этот сценарий от регистрации до выгрузки можно командой
`make smoke`. Скрипт создаёт отдельные тестовые аккаунты при каждом запуске.
Для другого адреса задайте `API_URL`. В таблице используются те же операции.
Проверьте настройку и запись через флажок по инструкции Google Таблиц.

## Проверка Redis

В Ledger используется `go-redis/v9`. В Redis хранятся JSON-ответы двух методов.

| Запрос | Срок хранения | Поля ключа после префикса |
| --- | ---: | --- |
| `GET /api/reports/summary?from=2026-12-01&to=2026-12-31` | 300 с | Владелец, начало и конец периода, версия |
| `GET /api/budgets` и `GET /api/budgets?month=2026-12` | 20 с | Владелец, `all` или месяц, версия |

В Compose адрес по умолчанию — `redis:6379`, при запуске Ledger из Go —
`localhost:6379`. Переменная `REDIS_ADDR` переопределяет адрес.
`REDIS_DB` выбирает базу (по умолчанию 0). Если задать `REDIS_PASSWORD` в
`.env`, Compose передаст его серверу Redis и Ledger. Порт 6379 остаётся внутри сети.

После [локального запуска](#локальный-запуск) выполните из корня проекта
в PowerShell с Python 3. Скрипт регистрирует два тестовых аккаунта, дважды
запрашивает списки и отчёт, затем меняет лимит и сверяет ответы.

```powershell
python .\scripts\smoke.py
docker compose logs ledger | Select-String 'Redis connected|budgets cache|report cache'
curl.exe -fsS http://127.0.0.1:9091/metrics | Select-String '^cashcraft_redis_operations_total'
```

В Linux и macOS используйте `make smoke` и `docker compose logs ledger`.
В журнале для одного пользователя и периода видны следующие пары записей
(время и служебные поля опущены).

```text
msg="budgets cache" service=ledger cache=miss month=2026-12 version=1
msg="budgets cache" service=ledger cache=hit month=2026-12 version=1
msg="report cache" service=ledger cache=miss from=2026-12-01 to=2026-12-31 version=2
msg="report cache" service=ledger cache=hit from=2026-12-01 to=2026-12-31 version=2
```

После изменения лимита с 3 000 до 3 500 ₽ оба списка сразу показывают
3 500 ₽. При расходах 2 740 ₽ доля использованного бюджета меняется с
91,33 % до 78,29 %. [Как меняются ключи](ledger/README.md#ключи-redis).

### Работа при отказе Redis

На чистом стенде можно запустить приложение без Redis. Для этого укажите
только Gateway. Compose поднимет его зависимости, включая Ledger и PostgreSQL.

```bash
docker compose up -d --build --wait gateway
make smoke
docker compose up -d redis
```

Через две секунды запросите отчёт дважды за один период без новых записей.
При первом обращении к пустому кешу Ledger запишет в лог `cache=miss`,
при повторе — `cache=hit`. Если Redis недоступен, Ledger вернёт отчёт из
PostgreSQL. При восстановлении Redis перезапускать Ledger не нужно.

```bash
docker compose logs ledger
curl -fsS http://127.0.0.1:9091/metrics
```

Порт метрик задаёт `LEDGER_METRICS_PORT`. Compose публикует его только на
локальном интерфейсе. [Счётчики и время операций](ledger/README.md#метрики)
доступны напрямую у Ledger, через публичный Gateway маршрут не проходит.

## Проверки

```bash
make test
make coverage
go tool cover -func=cover.out
make smoke
```

`make test` запускает тесты с детектором гонок и `go vet`. Для проверки двух
независимых соединений с PostgreSQL запустите тот же стенд с дополнительным
файлом тестовых портов и передайте DSN **роли Ledger**.

```bash
docker compose -f docker-compose.yml -f deploy/test-ports.yml up -d --wait
TEST_LEDGER_DATABASE_URL='postgres://cashcraft_ledger:YOUR_PASSWORD@127.0.0.1:55432/cashcraft?sslmode=disable' make integration
```

Отдельный тест запускает Redis в Testcontainers, приостанавливает контейнер,
проверяет новые суммы отчёта и бюджета после восстановления кеша и останавливает Redis.
Нужен работающий Docker Engine. Тест не трогает Redis из Compose.

```bash
make redis-integration
```

Без Make используйте `go test -race -tags=redisintegration -run '^TestRedisOutage$' -count=1 -timeout=3m ./ledger/internal/cache`.

В репозитории приложен профиль [cover.out](cover.out), полученный запуском
`make coverage-integration` с тем же DSN.

При локальном запуске процессов Go Auth и Ledger читают `DATABASE_URL` или
`DB_HOST`, `DB_PORT`, `DB_NAME`, `DB_USER`, `DB_PASSWORD`, `DB_SSLMODE`.
Gateway использует `AUTH_TARGET`, `LEDGER_TARGET` и `GATEWAY_ADDR`.
Параметры Ledger описаны в разделе [Проверка Redis](#проверка-redis).
