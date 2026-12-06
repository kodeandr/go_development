# Cashcraft: бюджеты и расходы

Cashcraft хранит бюджеты и расходы в PostgreSQL и кеширует сводные отчёты
в Redis на 30 секунд. Два Go-модуля, `gateway` и `ledger`, объединены в `go.work`.
Локальный `replace` в Gateway позволяет собрать модуль и без Go workspace.

## Архитектура

Gateway принимает HTTP-запросы и вызывает Ledger по gRPC. Ledger проверяет
бюджеты и сохраняет расходы в PostgreSQL. Отчёты кешируются в Redis.

| Пакет | Ответственность |
| --- | --- |
| `proto/ledger/v1` | Контракт `LedgerService` для бюджетов, транзакций, отчёта и импорта |
| `gateway/internal/api` | HTTP, JSON, дедлайны и отображение ошибок |
| `gateway/internal/ledgerclient` | gRPC-клиент и преобразование моделей |
| `ledger/internal/grpcapi` | gRPC-сервер и проверка готовности хранилищ |
| `ledger/internal/service` | Правила бюджета, импорт через пул воркеров и конкурентный расчёт отчёта |
| `ledger/internal/repository/pg` | PostgreSQL и транзакции с блокировкой по категории |

По gRPC деньги передаются целым числом копеек, даты — строкой `YYYY-MM-DD`.
Проверка лимита и запись расхода выполняются в одной транзакции Ledger.
После фиксации расхода меняется версия кеша отчётов.

## Запуск в Docker Compose

Выполните команды из корня проекта. Понадобится Docker с Compose v2.

```bash
cp .env.example .env
make compose-up
docker compose ps -a
curl -fsS http://localhost:8080/ping
curl -fsS http://localhost:8080/ready
```

В PowerShell используйте `Copy-Item .env.example .env`,
`docker compose up -d --build --wait` и `curl.exe`.

Compose ждёт готовности PostgreSQL и Redis. Контейнер `migrate` применяет
миграции Goose и завершается с кодом 0, затем запускается Ledger.
Gateway становится `healthy`, когда проверка Ledger и его хранилищ
через gRPC проходит. `/ping` возвращает `pong`, `/ready` и `/healthz`
возвращают `200 {"status":"ok"}` или `503` при отказе зависимости.

```bash
docker compose exec -T gateway wget -Y off -qO- http://127.0.0.1:8080/ready
make logs
make compose-down
```

Имя проекта Compose — `cashcraft-hw12`. Том `postgres_data` сохраняется
при остановке. Инструкция для виртуальной машины описана в
[README_DEPLOY.md](gateway/README_DEPLOY.md). PostgreSQL и Redis доступны с хоста только по loopback
для локальных миграций и тестов. gRPC доступен внутри сети Compose.

| Переменная | Значение по умолчанию и назначение |
| --- | --- |
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | `postgres`, `postgres`, `cashapp`. Реквизиты учебной БД. |
| `POSTGRES_HOST_PORT`, `REDIS_HOST_PORT`, `GATEWAY_HOST_PORT` | `5432`, `6379`, `8080`. Порты на хосте. |
| `GATEWAY_BIND` | `127.0.0.1`. Интерфейс хоста для проброса HTTP-порта. |
| `DATABASE_URL` | Хостовый DSN для Goose и локального Ledger. При смене реквизитов или порта PostgreSQL скорректируйте DSN. |
| `COMPOSE_DATABASE_URL` | Необязательный общий DSN для миграций и Ledger внутри Compose. По умолчанию используются реквизиты `db`. |
| `LEDGER_LISTEN_ADDR` | `:50051`. Адрес прослушивания локального Ledger. |
| `LEDGER_ADDR` | `localhost:50051`. Адрес Ledger для локального Gateway. Для Compose используется `LEDGER_COMPOSE_ADDR`, по умолчанию `ledger:50051`. |
| `REDIS_ADDR`, `REDIS_DB`, `REDIS_KEY_PREFIX` | `localhost:6379`, БД `0`, префикс `cashcraft:`. В Compose Ledger обращается к `redis:6379`. |
| `GATEWAY_ADDR`, `GATEWAY_REQUEST_TIMEOUT` | `:8080` и `2s`. HTTP-дедлайн передаётся в gRPC. |

### Сборка и генерация

Для локальной сборки нужен Go 1.24 или новее. Для генерации используйте
`protoc` 30.2 и плагины версий, зафиксированных в Makefile.

```bash
make proto-tools
make proto
make build
```

Сгенерированные пакеты в `ledger/ledger/v1` и `gateway/ledger/v1`
входят в репозиторий. Образы можно собрать отдельно.

```bash
docker build -t cashcraft-hw12-ledger:local ./ledger
docker build -f gateway/Dockerfile -t cashcraft-hw12-gateway:local .
```

Если сборка идёт через HTTPS-прокси, её этапы загрузки Go-модулей принимают
доверенный CA через секрет BuildKit `build_ca`.

### Запуск Go и миграции с хоста

```bash
make up
make tools
make migrate-up
```

`make up` запускает PostgreSQL и Redis. `make migrate-up` и `make migrate-down`
читают экспортированный `DATABASE_URL` или значение из `.env`.
DSN по умолчанию — `postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable`.

Для локального запуска экспортируйте нужные значения `.env` в окружение.
В одном терминале выполните `make run-ledger`, в другом — `make run-gateway`.
`make migrate-down` откатывает одну миграцию и удаляет данные затронутой
таблицы. Выполняйте его при остановленных приложениях.

## HTTP API

| Метод | Путь | Результат |
| --- | --- | --- |
| POST | `/api/budgets` | Создание или обновление бюджета, 201 |
| GET | `/api/budgets` | Бюджеты по категориям, 200 |
| POST | `/api/transactions` | Новый расход, 201; превышение бюджета — 409 |
| GET | `/api/transactions` | Расходы по `date DESC, id DESC`, 200 |
| POST | `/api/transactions/bulk?workers=4` | Пакетный импорт расходов со сводкой, 200 |
| GET | `/api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD` | Суммы по категориям за включительный период, 200 |

```bash
curl -i -X POST http://localhost:8080/api/budgets \
  -H 'Content-Type: application/json' \
  -d '{"category":"Продукты","limit":5000.00}'
curl -i -X POST http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d '{"amount":1250.50,"category":"Продукты","description":"Покупка в магазине","date":"2026-01-15"}'
curl -sS http://localhost:8080/api/budgets
curl -sS http://localhost:8080/api/transactions
```

Ошибки API имеют формат `{"error":"..."}`: 400 — валидация или неверный JSON,
409 — `budget exceeded`, 500 — внутренняя ошибка. Ответы API, включая 404/405,
имеют `Content-Type: application/json; charset=utf-8`. Для старого проверочного
маршрута `/ping` сохранено текстовое тело `pong`. Middleware журналирует метод,
путь и длительность каждого запроса.

Например, для февральских расходов `350.00` на книги и `89.50` на транспорт
запрос и ответ выглядят так.

```bash
curl -sS 'http://localhost:8080/api/reports/summary?from=2026-02-01&to=2026-02-28'
```

```json
{
  "from": "2026-02-01",
  "to": "2026-02-28",
  "total": 439.50,
  "by_category": [
    {"category": "Книги", "amount": 350.00},
    {"category": "Транспорт", "amount": 89.50}
  ]
}
```

Обе границы обязательны. Некорректные даты дают `400` с описанием ошибки.
За период без расходов API возвращает нулевой итог и пустой массив категорий.
Другие примеры запросов приведены в [инструкции Gateway](gateway/README.md).

## Пакетный импорт расходов

`POST /api/transactions/bulk` принимает JSON-массив с теми же полями, что и
одиночный запрос. Параметр `workers` принимает целое число от 1 до 8, по
умолчанию 4. Gateway полностью разбирает тело до начала импорта. Неверный
параметр или JSON возвращает `400`. Ограничение тела составляет 1 МиБ.

Для каждой строки Ledger применяет обычную проверку суммы, даты и бюджета.
После полного прохода API возвращает `200` со сводкой, в том числе когда
отклонены все строки. Индексы в `errors` начинаются с нуля и идут по
возрастанию. Пустой массив даёт нулевые счётчики и `"errors":[]`.

На чистой учебной базе установите лимит `1000.00` и запишите январский расход
`650.00`. Затем отправьте две февральские покупки на оставшиеся `350.00`
вместе с расходом на транспорт и строкой с отрицательной суммой.

```bash
curl -sS http://localhost:8080/api/budgets \
  -H 'Content-Type: application/json' \
  -d '{"category":"Книги","limit":1000.00}'

curl -sS http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d '{"category":"Книги","amount":650.00,"date":"2026-01-31"}'

curl -sS 'http://localhost:8080/api/transactions/bulk?workers=1' \
  -H 'Content-Type: application/json' \
  -d '[
    {"category":"Книги","amount":350.00,"date":"2026-02-01"},
    {"category":"Книги","amount":350.00,"date":"2026-02-02"},
    {"category":"Транспорт","amount":89.50,"date":"2026-02-02"},
    {"category":"Кофе","amount":-10.00,"date":"2026-02-02"}
  ]'
```

```json
{
  "accepted": 2,
  "rejected": 2,
  "errors": [
    {"index": 1, "error": "budget exceeded"},
    {"index": 3, "error": "amount must be between 0.01 and 999999999999.99"}
  ]
}
```

Для проверки с `workers=4` повторите сценарий с новой категорией бюджета.
Одна из двух покупок пройдёт, поэтому индекс ошибки бюджета будет `0` или
`1`. Итоги составят два принятых и два отклонённых расхода, а сумма по
категории с лимитом достигнет ровно `1000.00`.

При отмене выдача заданий останавливается, а Ledger собирает результаты уже
начатых операций. Gateway использует общий ответ `504` с телом
`{"error":"request canceled or timed out"}`. Успешно записанные расходы
остаются в PostgreSQL. Перед повторной отправкой после `504` проверьте список
расходов, чтобы избежать дубликатов.

## Таймауты запросов

Gateway задаёт общий лимит `2s` на обработку каждого запроса. Переменная
`GATEWAY_REQUEST_TIMEOUT` принимает положительную длительность Go, например
`1500ms` или `5s`. Неверное значение останавливает запуск Gateway с ошибкой.

По истечении дедлайна Gateway возвращает `504 Gateway Timeout` с JSON
`{"error":"request canceled or timed out"}`. При разрыве соединения контекст
также отменяется, чтобы PostgreSQL и горутины отчёта завершили работу.

Для проверки запустите Gateway с коротким таймаутом и свежим префиксом кеша.

```bash
GATEWAY_REQUEST_TIMEOUT=1s REDIS_KEY_PREFIX="cashcraft:timeout:$(date +%s):" \
  docker compose up -d --wait ledger gateway
```

В отдельном терминале подключитесь к локальной тестовой БД.

```bash
docker compose exec db psql -U postgres -d cashapp
```

В сессии PostgreSQL оставьте открытой транзакцию с блокировкой таблицы.

```sql
BEGIN;
LOCK TABLE expenses IN ACCESS EXCLUSIVE MODE;
```

В третьем терминале выполните запрос. Ожидается `504` и JSON-ошибка.

```bash
curl -i 'http://localhost:8080/api/reports/summary?from=2026-02-01&to=2026-02-28'
```

В логе Ledger появится `report calculation stopped` с причиной отмены.
Выполните `ROLLBACK` в сессии PostgreSQL, перезапустите Gateway с обычным
таймаутом через `docker compose up -d --force-recreate --wait gateway` и
повторите запрос. Ожидается `200`. У короткого запроса таймаут
может наступить раньше первого тика heartbeat.

## Правила и хранение

- `Transaction` и `Budget` реализуют `Validatable`. Методы `Validate` возвращают
  ошибки и не пишут в журнал; функция `CheckValid` работает с обоими типами.
- Расход должен быть положительным. Нулевые и отрицательные суммы отклоняются,
  как требуется в ДЗ №4 и №6. SQL-проверка `amount <> 0` оставлена по схеме ДЗ №7;
  прикладная валидация намеренно строже ограничения таблицы.
- Категория обязательна, дата расхода — корректная `YYYY-MM-DD`. Лимит бюджета
  положительный. В JSON деньги передаются числами с точкой и не более чем двумя
  дробными знаками, без экспоненциальной записи.
- Деньги хранятся в Go целым количеством копеек, в БД — `NUMERIC(14,2)`.
  Погрешностей вычислений через `float64` нет.
- Повторная запись бюджета выполняет UPSERT. Без бюджета расходы разрешены.
  При наличии бюджета сумма всех расходов категории вместе с новым расходом
  не должна превышать лимит. Равенство разрешено, бюджет не привязан к месяцу.
- Проверка лимита и INSERT идут в одной SQL-транзакции. Изменение бюджета и
  добавление расхода используют одну advisory-блокировку категории, защищая
  лимит от параллельных запросов.
- Отчёт кешируется в Redis на 30 секунд. В журнале видны `cache=miss` и
  `cache=hit`. После записи расхода меняется версия ключей отчётов. Списки
  бюджетов не кешируются: это необязательная часть задания.

При отказе Redis во время работы отчёт читается из PostgreSQL. Сохранённый
расход не превращается в ошибку из-за неудачной инвалидации кеша; в таком случае
старый отчёт может оставаться доступным до истечения TTL.

Настройки `DATABASE_URL`, `DB_*`, `REDIS_*`, пул 10 open / 5 idle и загрузка
бюджетов через `io.Reader` описаны в [ledger/README.md](ledger/README.md).

## Тесты и покрытие

```bash
make build
make test
make coverage
```

Unit-тесты табличные, с `t.Run`; независимые проверки помечены `t.Parallel`.
`make test` включает `-race` и `go vet`. Для `-race` нужен C-компилятор.
`make coverage` создаёт `cover.out`, `cover.html` и печатает процент покрытия.

Интеграционные тесты работают с настоящими PostgreSQL и Redis:

```bash
make up
make tools
TEST_DATABASE_URL='postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable' \
  make integration
TEST_DATABASE_URL='postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable' \
  make coverage-integration
```

Тесты создают и удаляют отдельные схемы PostgreSQL; роли нужно право
`CREATE SCHEMA`. Для Redis используется БД 15 с уникальными префиксами,
без `FLUSHDB`. Для другой установки задайте `TEST_REDIS_ADDR` и при необходимости
`TEST_REDIS_PASSWORD`. Общая обвязка `ledger/testsupport` готовит и очищает схему и ключи через `t.Cleanup`.

Проверяются SQL-ограничения, up/down, UPSERT, положительные суммы, достижение
лимита, отказ без вставки, конкурентные расходы, повторное подключение,
импорт JSON, cache hit/miss, TTL, инвалидация и отказ Redis. HTTP-тесты проходят
полную цепочку POST бюджета → POST расхода → GET → 409 через настоящий Ledger,
а также проверяют DTO, заголовки и ошибки.

```bash
make migrate-up
make smoke
```

`make smoke` запускает два Go-процесса. Проверяются бюджет 1 000 ₽, расход
600 ₽, отказ на 500 ₽ и пакет, в котором приняты 100 ₽ и отклонена строка
с неверной датой. Итог отчёта — 700 ₽. После остановки Ledger `/ping`
продолжает отвечать, а `/ready` возвращает `503`. После перезапуска Ledger
и Gateway сценарий сверяет сохранённые данные.

Для работающего стенда выполните `API_URL=http://localhost:8080 python3 scripts/smoke.py`.
Сценарий оставляет тестовые записи в уникальной категории `smoke-...`.
Локальные процессы используют Redis DB 15 (`SMOKE_REDIS_DB`).

Для ручной проверки используйте новую категорию «Книги». Установите лимит
`1000.00`, запишите `650.00` за январь и одновременно отправьте два февральских
расхода по `350.00`. Ожидаются один `201` и один `409`. Февральский отчёт
должен показать `350.00`, а список расходов этой категории — две записи
на общую сумму `1000.00`.

Связь требований заданий с текущей реализацией приведена в
[docs/requirements.md](docs/requirements.md).

## Остановка

`Ctrl+C` или `SIGTERM` даёт активным запросам время на завершение. Gateway закрывает gRPC-клиент, Ledger закрывает подключения к PostgreSQL и Redis.
`docker compose down` или `make compose-down` останавливает стенд и сохраняет данные
PostgreSQL в именованном томе `postgres_data`.
`docker compose down -v` также удалит volume и все данные учебной БД.
