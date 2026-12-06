# Соответствие требованиям

| Критерий ДЗ №12 | Реализация и проверка |
| --- | --- |
| Protobuf и генерация в обоих модулях | `proto/ledger/v1/ledger.proto`, `make proto-tools`, `make proto` |
| Отдельный Ledger, gRPC и доменные ошибки | `ledger/cmd/ledger`, `ledger/internal/grpcapi` |
| Дедлайн и HTTP 400/409/504/500 | `gateway/internal/ledgerclient`, `gateway/internal/api`, `TestHTTPContract` |
| Compose и миграции перед стартом | `make compose-up`, `docker compose ps -a` |
| Готовность, завершение и перезапуск | `GET /ready`, `SIGTERM` и `make smoke` |
| Бюджеты, расходы, отчёт и JSON-импорт | `make integration`, `make smoke` и cURL из README |

| Критерий ДЗ №11 | Реализация и проверка |
| --- | --- |
| Двухэтапная сборка Gateway и Ledger | `gateway/Dockerfile` и `ledger/Dockerfile`, отдельные команды `docker build` |
| Сеть и готовность хранилищ | `docker-compose.yml`, DNS-имена `db` и `redis`, healthcheck и условия запуска Gateway |
| Явные миграции Goose | Раздел «Запуск в Docker Compose» в README, ручной запуск и запуск через контейнер `migrate` |
| Статус Gateway и API | `docker compose ps`, `wget` внутри контейнера, cURL с хоста для бюджета, расходов, отчёта и импорта |
| Сохранность данных | Том `postgres_data`. После `down` и повторного запуска бюджеты и расходы читаются через API. |

| Критерий ДЗ №10 | Реализация и проверка |
| --- | --- |
| HTTP-эндпоинт, параметр workers, частичный успех | `gateway/internal/api/bulk.go`, `TestIntegrationGatewayAPI/bulk`, тесты ошибок входа в `bulk_test.go` |
| Каналы jobs и results, WaitGroup, отдельный коллектор и атомарные счётчики | `ledger/internal/service/bulk.go`, `TestBulkImportRunsWorkersConcurrently` |
| Отмена SQL, сводка завершённых заданий и ответ 504 | `TestBulkImportReturnsPartialSummaryOnCancel`, `TestBulkImportCountsCommitImmediatelyBeforeCancel`, `TestBulkImportTimeoutUsesGatewayError` |
| Детектор гонок и сборка | `make test`, `make integration`, `make build`, `make smoke` |

| Критерий ДЗ №9 | Реализация и проверка |
| --- | --- |
| Таймаут на всех API-маршрутах | `gateway/internal/api/middleware.go`, `TestAPITimeoutReachesReportAndBudgets`, `TestCanceledRequestDiscardsLateResponse` |
| Валидация дат и JSON-сводка | Контракт маршрута проверяет `TestIntegrationGatewayAPI`, включительные границы и кеш проверяет `TestIntegrationReportCache` |
| Горутина на категорию, `WaitGroup` и сбор результатов | `ledger/internal/service/report.go`, `TestReportCalculatesCategoriesConcurrently` и детектор гонок в `make test` |
| Отмена работы и остановка heartbeat | `TestReportStopsWorkersOnCancellation` и `TestReportHeartbeatExitsOnCancel` |
| Контексты SQL и ручная проверка `504` | `ledger/internal/repository/pg/expenses.go` и сценарий с блокировкой PostgreSQL в разделе «Таймауты запросов» |

В ДЗ №8 выделены домен, репозитории и сервис. Бюджеты и расходы хранятся
в PostgreSQL, отчёты кешируются в Redis.

| Критерий ДЗ №8 | Реализация и проверка |
| --- | --- |
| Сущности и контракты домена | `ledger/domain` содержит модели, валидацию и интерфейсы хранения |
| SQL изолирован в репозиториях | `ledger/internal/repository/pg` реализует контракты, включая транзакцию категории |
| Валидация и лимит в сервисе | `ledger/internal/service`, табличный тест бюджетного правила и интеграционная проверка параллельной записи |
| Сборка и освобождение ресурсов | `ledger.Open` возвращает `Service` и `closeFn`. Тест проверяет отмену контекста и закрытие подключений |
| Gateway работает через интерфейс | `gateway/main.go` вызывает фабрику, `internal/api` использует интерфейс обработчиков. Подготовка тестовой БД вынесена в `ledger/testsupport` |
| Сборка и регрессия | `make build`, `make test`, `make integration`, `make smoke` и cURL из `gateway/README.md` |

| Требование | Реализация и проверка |
| --- | --- |
| Два отдельных модуля Gateway и Ledger | `gateway/go.mod`, `ledger/go.mod`, общий `go.work`, локальный `replace` |
| GET `/ping` → 200 `pong` | `gateway/internal/api/handler.go`, unit-тест |
| `Transaction`, `Budget`, методы валидации | `ledger/domain/models.go`, табличные unit-тесты |
| `Validatable`, `CheckValid` | `ledger/domain/models.go`, проверка обоих типов через один интерфейс |
| Импорт JSON через `io.Reader` | `ledger/internal/service/load.go`, флаг `-budgets`, `os.Open` и `bufio.NewReader` |
| Gateway импортирует Ledger | `gateway/main.go`, вызов `ledger.Open` и методов через HTTP-слой |
| DTO и преобразователи | `CreateTransactionRequest`, `TransactionResponse`, `CreateBudgetRequest`, `BudgetResponse` в `gateway/internal/api/dto.go` |
| Контракт бюджета `category`, `limit` | DTO Gateway и интеграционный HTTP-тест; SQL `limit_amount` не виден клиенту |
| Валидация до записи, Amount > 0 | Доменная проверка в сервисе Ledger, тесты нулевых и отрицательных сумм |
| JSON, статусы 201/200/400/409/500, пустые массивы | `gateway/internal/api`, unit- и интеграционные HTTP-тесты |
| Middleware: метод, путь, длительность | `gateway/internal/api/middleware.go`, тест журнала |
| Схема, ограничения и миграции Goose | `ledger/migrations`, проверка up/down на отдельных схемах PostgreSQL |
| `sql.Open` + Ping, DSN из env, ошибки старта | `ledger/internal/repository/pg`, `ledger/internal/config`, `ledger/app.go` |
| UPSERT и чтение из таблиц | `ledger/internal/repository/pg`, интеграционные тесты на настоящей БД |
| Бюджет: 409, запись не появляется | SQL-транзакция с блокировкой категории; отдельные HTTP- и конкурентные тесты |
| Redis, env, успешное подключение | `ledger/internal/cache`, `ledger/app.go` |
| Кеш отчёта, hit/miss, TTL 30 секунд | `GetReportSummary`, проверка TTL, кеша при закрытой БД, истечения и инвалидации |
| Данные переживают перезапуск | Повторное подключение в Go-тесте и `scripts/smoke.py` с перезапуском обоих процессов |
| Пул 10 open / 5 idle | `ledger/internal/repository/pg/connect.go`, проверка лимита open в интеграционном тесте |
| Table-driven, t.Run, t.Parallel, покрытие | Go-тесты, `make coverage`, `make coverage-integration` |
| README двух сервисов, cURL, up/down, Redis env | `gateway/README.md`, `ledger/README.md` и корневой README |

Интеграционные тесты используют отдельные схемы PostgreSQL и префиксы Redis.
Демонстрационные записи находятся в тестах и в файле примера для импорта.

Отрицательные суммы не принимаются согласно валидации ДЗ №4 и №6. Ограничение
таблицы `amount <> 0` соответствует схеме ДЗ №7 и не заменяет проверку домена.
Кеш бюджетов опционален и не реализован: списки читаются из PostgreSQL.

Для сдачи требуется опубликовать изменения в GitHub и предоставить преподавателю
доступную ссылку на репозиторий. Локальная проверка сама по себе не подтверждает
публикацию или открытость доступа.
