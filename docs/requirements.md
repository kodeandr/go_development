# Самопроверка итогового проекта

## Язык Go

| Критерий | Реализация и проверка |
| --- | --- |
| Репозиторий и запуск | README, `.env.example`, один `docker compose up -d --build --wait`, `/ping`, OpenAPI |
| Базовое API | POST и GET для бюджетов и расходов, фильтры, `TestHTTPContract`, `make smoke` |
| PostgreSQL и Goose | `ledger/migrations`, раздельные роли, месячный upsert и именованный том |
| Бюджет, отчёт и CSV | `TestCheckExpense`, `TestReportUsesFullMonthlyLimits`, сравнение суммы отчёта с выгрузкой в `make smoke` |
| Тестирование | `make test`, `cover.out`, `TestConcurrentWritesAcrossConnections` с двумя пулами PostgreSQL |
| Redis | Ключ с владельцем, периодом и версией. Повтор даёт `cache=hit`, после записи — `cache=miss`. [Метрики и работа без кеша](../ledger/README.md#отказ-redis), тест с остановкой Redis — `make redis-integration`. |
| gRPC | Три отдельных процесса и явные RPC в `api/rpc/cashcraft.proto`, таблица статусов в Gateway |
| JWT | Открыты только `/ping`, регистрация и вход. Auth подписывает Ed25519, Gateway и Ledger проверяют JWT. |
| Google Таблицы | [Шаблон XLSX, Apps Script и установка триггера](../sheets/README.md) |
| CSV-импорт | Структурная проверка файла, четыре валидатора, последовательная запись, сводка и безопасный повтор |

Сценарий проверки и числа для защиты приведены [в README](../README.md#что-проверить-на-защите).

## Нереляционные базы данных

| Критерий | Где проверить |
| --- | --- |
| Redis и параметры окружения (1) | [Compose](../docker-compose.yml), [пример настроек](../.env.example), [подключение Ledger](../ledger/cmd/ledger/main.go). В журнале при доступном сервере есть `Redis connected` и номер базы. |
| Клиент и TTL отчёта (4) | [Клиент go-redis](../ledger/internal/cache/redis.go), [отчёт за период](../ledger/internal/service/report.go), тест `TestReportCacheLifecycle`. |
| Повторный запрос (4) | [Команды и фрагмент журнала](../README.md#проверка-redis). Скрипт [smoke.py](../scripts/smoke.py) запрашивает один период дважды. |
| Списки бюджетов (1) | [ListBudgets](../ledger/internal/grpcapi/server.go), [ключи по месяцу и владельцу](../ledger/internal/service/budgets.go), [тесты TTL и изоляции](../ledger/internal/cache/budgets_test.go). |
