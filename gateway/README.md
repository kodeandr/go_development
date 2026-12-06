# Gateway

Gateway принимает HTTP-запросы и вызывает Ledger по gRPC. HTTP DTO находятся
в `internal/api/dto.go`, gRPC-адаптер — в `internal/ledgerclient`.
Адрес Ledger задаётся через `LEDGER_ADDR`: `localhost:50051` при локальном
запуске Go и `ledger:50051` в Docker Compose.

## Запуск

См. [инструкцию Docker Compose](../README.md#запуск-в-docker-compose).
Для запуска Go сначала запустите отдельный Ledger с мигрированной базой,
затем выполните `make run-gateway` в другом терминале.

```bash
curl -fsS http://localhost:8080/ping
curl -fsS http://localhost:8080/ready
```

`/ready` проверяет Ledger и его хранилища, при их отказе отвечает `503`.

## cURL

Проверка сервера из ДЗ №2:

```bash
curl -i http://localhost:8080/ping
# 200, pong
```

Создание бюджета (`201`). Повторный POST обновляет лимит без второй строки:

```bash
curl -i -X POST http://localhost:8080/api/budgets \
  -H 'Content-Type: application/json' \
  -d '{"category":"Продукты","limit":5000.00}'
```

Расход в пределах лимита (`201`, в ответе есть сгенерированный `id`):

```bash
curl -i -X POST http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d '{"amount":1250.50,"category":"Продукты","description":"Покупка в магазине","date":"2026-01-15"}'
```

Превышение бюджета (`409 {"error":"budget exceeded"}`, вставки нет):

```bash
curl -i -X POST http://localhost:8080/api/transactions \
  -H 'Content-Type: application/json' \
  -d '{"amount":4000.00,"category":"Продукты","description":"Сверх лимита","date":"2026-01-15"}'
```

Списки из PostgreSQL (`200`, пустой список — `[]`):

```bash
curl -sS http://localhost:8080/api/budgets
curl -sS http://localhost:8080/api/transactions
```

Отчёт, оба параметра обязательны, обе даты включены:

```bash
curl -sS 'http://localhost:8080/api/reports/summary?from=2026-01-01&to=2026-01-31'
curl -sS 'http://localhost:8080/api/reports/summary?from=2026-01-01&to=2026-01-31'
```

На чистой базе после примеров выше:

```json
{
  "from": "2026-01-01",
  "to": "2026-01-31",
  "total": 1250.50,
  "by_category": [{"category": "Продукты", "amount": 1250.50}]
}
```

В консоли Gateway видны `cache=miss`, затем `cache=hit`. TTL — 30 секунд.
Middleware пишет HTTP-метод, путь и длительность каждого запроса.

Все ответы API имеют `Content-Type: application/json; charset=utf-8`.
Единый формат ошибки — `{"error":"..."}`: 400 для невалидных данных,
409 для бюджета, 500 для неожиданных ошибок; также предусмотрены JSON 404/405
и 415 для неверного Content-Type. `/ping` возвращает текст `pong`, как в ДЗ №2.

Поле бюджета — именно `limit`. Сумма расхода строго положительная. Деньги
передаются числами с максимум двумя дробными знаками, например `1250.50`.
Клиент не задаёт `id` расхода: он присваивается базой.

## Перезапуск

После запуска Ledger дождитесь восстановления `/ready` и повторите GET.
`make smoke` проверяет восстановление связи и сохранность данных после
перезапуска обоих процессов.
