# Cashcraft: бюджеты и расходы

Cashcraft хранит бюджеты и расходы в PostgreSQL и кеширует сводные отчёты
в Redis на 30 секунд. Два Go-модуля, `gateway` и `ledger`, объединены в `go.work`.
Локальный `replace` в Gateway позволяет собрать модуль и без Go workspace.

## Архитектура

| Пакет | Ответственность |
| --- | --- |
| `ledger/domain` | Бюджеты, расходы, денежный тип, валидация и контракты хранения |
| `ledger/internal/service` | Правила бюджета, регистрация расхода, импорт и отчёты |
| `ledger/internal/repository/pg` | Запросы PostgreSQL, блокировка категории и границы транзакции |
| `ledger/internal/cache` | Чтение, запись и инвалидация отчётов в Redis |
| `ledger/app.go` | Конфигурация, проверка подключений и сборка сервиса |
| `gateway/internal/api` | HTTP-маршруты, DTO и перевод ошибок сервиса в HTTP-ответы |

При старте Gateway вызывает `ledger.Open(ctx, logger)` и получает интерфейс
`ledger.Service` и функцию закрытия ресурсов. После успешного вызова
`defer closeFn()` освобождает подключения при завершении процесса.
Обработчики получают интерфейс API и функцию проверки подключений. Сервис и PostgreSQL-репозитории зависят от контрактов домена.

Проверка лимита выполняется в сервисе. Он читает бюджет и сумму расходов
через репозитории, привязанные к одной транзакции категории. При отказе
транзакция откатывается, при успехе фиксируется. Обновление бюджета использует
ту же блокировку. Версия кеша меняется после успешной фиксации расхода.

Отдельная команда Ledger использует ту же фабрику, поддерживает импорт бюджетов
из файла и обслуживает `/healthz` на порту 8081. HTTP-операции с бюджетами,
расходами и отчётами доступны через Gateway на порту 8080.

## Запуск в Docker Compose

Выполняйте команды из корня репозитория. Для сборки нужен Docker с Compose v2.
Миграции запускаются с хоста через Go 1.23 или новее и Goose.

Сначала запустите хранилища и дождитесь их готовности.

```bash
docker compose up -d --wait db redis
docker compose ps
```

Установите Goose v3.24.3 и примените миграции. С настройками по умолчанию
подойдёт DSN из `Makefile`, который указывает на порт PostgreSQL на хосте.

```bash
make tools
make migrate-up
```

В PowerShell тот же шаг можно выполнить через Go.

```powershell
go run -tags "no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb" github.com/pressly/goose/v3/cmd/goose@v3.24.3 -dir ./ledger/migrations postgres "postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable" up
```

После миграций соберите и запустите Gateway.

```bash
docker compose up -d --build --wait gateway
docker compose ps
docker compose exec -T gateway wget -Y off -qO- http://127.0.0.1:8080/ping
curl -fsS http://localhost:8080/ping
```

В `docker compose ps` у Gateway должен быть статус `healthy`. Обе проверки
`/ping` возвращают `pong`. Эндпоинт `/healthz` дополнительно проверяет
подключения к PostgreSQL и Redis. В PowerShell используйте `curl.exe`.

| Настройка | По умолчанию и назначение |
| --- | --- |
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | `postgres`, `postgres`, `cashapp`. Используются при инициализации тома и передаются Gateway как `DB_USER`, `DB_PASS`, `DB_NAME`. |
| `DATABASE_URL` | DSN Goose и локального запуска Go. Например, `postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable`. При смене реквизитов в Compose укажите соответствующий DSN и для миграций. |
| `DB_HOST`, `DB_PORT`, `DB_SSLMODE` | В контейнере Gateway заданы `db`, `5432`, `disable`. Ledger собирает из этих переменных DSN. |
| `REDIS_ADDR`, `REDIS_DB`, `REDIS_KEY_PREFIX` | В Compose используются `redis:6379`, БД `0` и префикс `cashcraft:`. С хоста Redis доступен на `localhost:6379`. |
| `GATEWAY_ADDR`, `GATEWAY_HOST_PORT` | Gateway слушает `:8080` в контейнере. Порт на хосте по умолчанию `8080`, его можно изменить. |
| `GATEWAY_REQUEST_TIMEOUT` | `2s`. Положительная длительность Go для HTTP-запроса. |

При необходимости скопируйте `.env.example` в `.env`. Compose использует
этот файл для подстановки значений. При запуске Go и Goose с хоста экспортируйте
переменные в окружение своего терминала.

### Сборка и запуск через Docker

Оба образа собираются из корня репозитория. Gateway нужен соседний модуль
`ledger`, на который указывает локальный `replace`. В Alpine копируется
только бинарник приложения. Compose запускает Gateway, PostgreSQL и Redis.
Код Ledger работает внутри процесса Gateway.

```bash
docker build -f gateway/Dockerfile -t cashcraft-gateway:local .
docker build -f ledger/Dockerfile -t cashcraft-ledger:local .
```

Если Go-модули загружаются через прокси с собственным доверенным CA, передайте
PEM-файл сборщику. Compose использует готовый образ при запуске
`docker compose up -d --no-build --wait gateway`.

```bash
docker build --secret id=build_ca,src=/path/to/ca-bundle.pem -f gateway/Dockerfile -t cashcraft-gateway:local .
```

Для отдельной проверки `docker run` остановите основной стенд командой
`docker compose down`, затем запустите хранилища в отдельном проекте.
Команды используют учебные настройки PostgreSQL по умолчанию.

```bash
docker compose -p cashcraft-dz11 up -d --wait db redis
make migrate-up
docker run --rm -d --name cashcraft-gateway-check \
  --network cashcraft-dz11_default -p 8080:8080 \
  -e DB_HOST=db -e REDIS_ADDR=redis:6379 cashcraft-gateway:local
curl -fsS --retry 10 --retry-connrefused --retry-delay 1 http://localhost:8080/ping
docker stop cashcraft-gateway-check
docker compose -p cashcraft-dz11 down
```

### Локальный запуск Go

Экспортируйте настройки из `.env.example`, затем выполните `make up`,
`make tools` и `make migrate-up`. В разных терминалах запустите
`make run-ledger` и `make run-gateway`. `make up` поднимает PostgreSQL
и Redis. Оба процесса Go подключаются к ним по адресам хоста.

## Миграции

В `ledger/migrations/` два файла Goose с секциями `Up` и `Down`:
таблицы `budgets`, `expenses` и индекс `(category, date)`.

```bash
.bin/goose -dir ./ledger/migrations postgres "$DATABASE_URL" up
.bin/goose -dir ./ledger/migrations postgres "$DATABASE_URL" status
.bin/goose -dir ./ledger/migrations postgres "$DATABASE_URL" down
```

`down` откатывает одну миграцию: сначала удаляет `expenses`, повторный вызов —
`budgets`. При откате данные удаляемой таблицы теряются. Миграции запускаются
отдельно, а не при каждом старте приложения.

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
GATEWAY_REQUEST_TIMEOUT=50ms REDIS_KEY_PREFIX="cashcraft:timeout:$(date +%s):" \
  docker compose up -d --force-recreate --wait gateway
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

В логе Gateway появится `report calculation stopped` с причиной отмены.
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

Сквозной сценарий сам запускает бинарные файлы на свободных локальных портах,
выполняет запросы через Gateway, перезапускает отдельный Ledger, затем Gateway
вместе с его экземпляром Ledger, и сравнивает сохранённые данные. После проверки
оба процесса останавливаются. В учебной БД остаётся бюджет и два расхода
с уникальной категорией `smoke-...`, имя выводится в консоль. Redis для сценария
используется в БД 15 (переопределяется через `SMOKE_REDIS_DB`). Не запускайте
сценарий на рабочей БД или одновременно с другими записывающими клиентами.

Для ручной проверки используйте новую категорию «Книги». Установите лимит
`1000.00`, запишите `650.00` за январь и одновременно отправьте два февральских
расхода по `350.00`. Ожидаются один `201` и один `409`. Февральский отчёт
должен показать `350.00`, а список расходов этой категории — две записи
на общую сумму `1000.00`.

Связь требований заданий с текущей реализацией приведена в
[docs/requirements.md](docs/requirements.md).

## Остановка

`Ctrl+C` или `SIGTERM` корректно завершает HTTP-сервер и закрывает подключения.
`docker compose down` или `make down` останавливает стенд и сохраняет данные
PostgreSQL в именованном томе `postgres_data`.
`docker compose down -v` также удалит volume и все данные учебной БД.
