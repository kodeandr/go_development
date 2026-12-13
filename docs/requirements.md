# Самопроверка итогового проекта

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
